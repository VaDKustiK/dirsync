package pairs

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"dirsync/src/devices"
	"dirsync/src/localfs"
)

type transferRun struct {
	pair    savedPair
	offer   transferRequest
	cancel  context.CancelFunc
	session uint64
}

var errTransferDeclined = errors.New("the other device declined this transfer")

// StartTransfer consumes the current comparison and freezes the backend
// selection. A second run requires a fresh comparison and an explicit click.
func (s *Service) StartTransfer(id string, revision uint64) error {
	device := s.devices.Status()
	connection, connected := devices.ConnectionContext(s.devices, device.Session)
	if !connected {
		return errors.New("connect to the device for this pair")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	pair, exists := s.config.Pairs[id]
	if s.closed || s.scan != nil || s.outgoing != nil || s.incoming != nil || !exists {
		return errors.New("a comparison or transfer is already in progress")
	}
	if device.Peer == nil || device.Peer.ID != pair.PeerID || s.previewID != id ||
		s.previewSeq != revision || s.previewSession != device.Session || s.preview == nil {
		return errors.New("run a new comparison before syncing this pair")
	}
	entries := s.preview.Selection(s.source)
	size, err := transferSize(entries)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(connection)
	run := &transferRun{pair: pair, cancel: cancel, session: device.Session, offer: transferRequest{
		Op: "offer", Run: newID(), Pair: id, Revision: pair.RemoteRevision, Push: pair.LocalSource, Items: entries,
	}}
	view := TransferView{ID: run.offer.Run, Phase: "waiting", Total: len(entries), Bytes: size,
		From: pair.Local.Path, To: pair.PeerName + " · " + pair.Remote}
	if !pair.LocalSource {
		view.From, view.To = view.To, view.From
	}
	s.outgoing, s.transfer = run, view
	s.clearPreview(id)
	go s.runTransfer(ctx, run, size)
	return nil
}

func (s *Service) CancelTransfer(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.transfer.ID != id {
		return
	}
	if s.outgoing != nil {
		s.outgoing.cancel()
	} else if s.incoming != nil {
		s.endRemote("cancelled", "Transfer cancelled.")
	}
}

func (s *Service) exchangeTransfer(ctx context.Context, run *transferRun, request transferRequest) (transferReply, error) {
	var result transferReply
	if err := ctx.Err(); err != nil {
		return result, err
	}
	request.Run = run.offer.Run
	body, err := json.Marshal(request)
	if err != nil {
		return result, err
	}
	if len(body) > devices.MaxResponseSize {
		return result, errors.New("the transfer selection is too large; sync a smaller selection")
	}
	reply, err := s.send(ctx, run.pair.PeerID, body)
	if err != nil {
		return result, err
	}
	if err := json.Unmarshal(reply, &result); err != nil {
		return result, errors.New("invalid response from the other device")
	}
	if len(result.Data) > transferChunk {
		return result, errors.New("the other device sent an oversized file chunk")
	}
	return result, nil
}

func (s *Service) runTransfer(ctx context.Context, run *transferRun, size int64) {
	phase, message := "interrupted", ""
	offered := false
	defer func() {
		if offered && phase != "finished" {
			cleanup, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			for cleanup.Err() == nil {
				if _, err := s.exchangeTransfer(cleanup, run, transferRequest{Op: "cancel"}); err == nil {
					break
				}
				select {
				case <-cleanup.Done():
				case <-time.After(100 * time.Millisecond):
				}
			}
			cancel()
		}
		s.mu.Lock()
		s.outgoing = nil
		s.transfer.Phase, s.transfer.Message, s.transfer.Current = phase, message, ""
		s.mu.Unlock()
		run.cancel()
	}()
	fail := func(err error) {
		message = err.Error()
		if errors.Is(err, context.Canceled) {
			if connection, ok := devices.ConnectionContext(s.devices, run.session); !ok || connection.Err() != nil {
				phase, message = "interrupted", "The device disconnected."
			} else {
				phase, message = "cancelled", "Transfer stopped."
			}
		} else if errors.Is(err, errTransferDeclined) {
			phase = "declined"
		}
	}
	if !run.pair.LocalSource {
		if err := run.pair.Local.CheckSpace(size); err != nil {
			fail(err)
			return
		}
	}
	if _, err := s.exchangeTransfer(ctx, run, run.offer); err != nil {
		fail(err)
		return
	}
	offered = true
	if err := s.awaitTransfer(ctx, run); err != nil {
		fail(err)
		return
	}
	s.mu.Lock()
	s.transfer.Phase = "running"
	s.mu.Unlock()
	completed, failed := 0, 0
	var lastFailure string
	for index, item := range run.offer.Items {
		if err := ctx.Err(); err != nil {
			fail(err)
			return
		}
		s.mu.Lock()
		s.transfer.Current = item.Path
		s.mu.Unlock()
		if err := s.transferItem(ctx, run, index, item); err != nil {
			if ctx.Err() != nil {
				fail(ctx.Err())
				return
			}
			if _, err := s.exchangeTransfer(ctx, run, transferRequest{Op: "skip", Index: index}); err != nil {
				fail(err)
				return
			}
			failed++
			lastFailure = item.Path + " · " + err.Error()
		} else {
			completed++
		}
		s.mu.Lock()
		s.transfer.Completed, s.transfer.Failed = completed, failed
		s.transfer.Message = lastFailure
		s.mu.Unlock()
	}
	_, err := s.exchangeTransfer(ctx, run, transferRequest{Op: "done", Completed: completed, Failed: failed})
	if err != nil {
		fail(err)
		return
	}
	phase, message = "finished", lastFailure
}

func (s *Service) awaitTransfer(parent context.Context, run *transferRun) error {
	ctx, cancel := context.WithTimeout(parent, 2*time.Minute)
	defer cancel()
	ticker := time.NewTicker(400 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
		reply, err := s.exchangeTransfer(ctx, run, transferRequest{Op: "state"})
		if err != nil {
			return err
		}
		switch reply.Phase {
		case "approval":
		case "running":
			return nil
		default:
			return errTransferDeclined
		}
	}
}

func (s *Service) transferItem(ctx context.Context, run *transferRun, index int, item localfs.TransferItem) error {
	var source *localfs.SourceFile
	var staged *localfs.StagedFile
	local := run.pair.Local
	push := run.pair.LocalSource
	if push {
		if item.Kind == "folder" {
			if err := local.CheckSourceFolder(item); err != nil {
				return err
			}
		} else {
			var err error
			source, err = local.OpenSource(item)
			if err != nil {
				return err
			}
			defer source.Close()
		}
	}
	if _, err := s.exchangeTransfer(ctx, run, transferRequest{Op: "begin", Index: index}); err != nil {
		return err
	}
	if item.Kind == "folder" {
		if !push {
			return local.CreateFolder(item)
		}
		return nil
	}
	if !push {
		var err error
		staged, err = local.Stage(item)
		if err != nil {
			return err
		}
		defer staged.Close()
	}
	for remaining := item.Size; remaining > 0; {
		request := transferRequest{Op: "chunk", Index: index}
		if push {
			data, err := source.ReadChunk(transferChunk)
			if err != nil {
				return err
			}
			request.Data = data
		}
		reply, err := s.exchangeTransfer(ctx, run, request)
		if err != nil {
			return err
		}
		count := len(request.Data)
		if !push {
			if err := staged.WriteChunk(reply.Data); err != nil {
				return err
			}
			count = len(reply.Data)
		}
		remaining -= int64(count)
		s.mu.Lock()
		s.transfer.Copied += int64(count)
		s.mu.Unlock()
	}
	finish := transferRequest{Op: "finish", Index: index}
	if push {
		var err error
		finish.Digest, err = source.Finish()
		if err != nil {
			return err
		}
	}
	reply, err := s.exchangeTransfer(ctx, run, finish)
	if err != nil {
		return err
	}
	if !push {
		if err := ctx.Err(); err != nil {
			return err
		}
		return staged.Commit(ctx, reply.Digest)
	}
	return nil
}
