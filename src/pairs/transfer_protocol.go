package pairs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"math"
	"os"
	"runtime"
	"time"

	"dirsync/src/devices"
	"dirsync/src/localfs"
)

const transferChunk = 256 << 10

type TransferView struct {
	ID        string `json:"id,omitempty"`
	Phase     string `json:"phase,omitempty"`
	From      string `json:"from,omitempty"`
	To        string `json:"to,omitempty"`
	Total     int    `json:"total"`
	Bytes     int64  `json:"bytes"`
	Copied    int64  `json:"copied"`
	Completed int    `json:"completed"`
	Failed    int    `json:"failed"`
	Current   string `json:"current,omitempty"`
	Message   string `json:"message,omitempty"`
	Automatic bool   `json:"automatic,omitempty"`
}

type transferRequest struct {
	Op        string                 `json:"transfer"`
	Run       string                 `json:"run"`
	Pair      string                 `json:"pair,omitempty"`
	Revision  string                 `json:"revision,omitempty"`
	Push      bool                   `json:"push,omitempty"`
	Items     []localfs.TransferItem `json:"items,omitempty"`
	Index     int                    `json:"index,omitempty"`
	Data      []byte                 `json:"data,omitempty"`
	Digest    string                 `json:"digest,omitempty"`
	Completed int                    `json:"completed,omitempty"`
	Failed    int                    `json:"failed,omitempty"`
	Automatic string                 `json:"automatic,omitempty"`
	Setup     bool                   `json:"setup,omitempty"`
	Scope     []string               `json:"scope,omitempty"`
}

type transferReply struct {
	Phase  string `json:"phase,omitempty"`
	Data   []byte `json:"data,omitempty"`
	Digest string `json:"digest,omitempty"`
}

type remoteTransfer struct {
	offer   transferRequest
	key     string
	session uint64
	folder  localfs.ApprovedFolder
	next    int
	index   int
	read    *localfs.SourceFile
	stage   *localfs.StagedFile
	stop    func() bool
	timer   *time.Timer
}

func transferSize(items []localfs.TransferItem) (int64, error) {
	if len(items) == 0 || len(items) > 50_000 {
		return 0, errors.New("select between 1 and 50,000 missing entries")
	}
	var size int64
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		if item.Size < 0 || item.Size > math.MaxInt64-size || seen[item.Path] {
			return 0, errors.New("invalid transfer selection")
		}
		size += item.Size
		seen[item.Path] = true
	}
	return size, nil
}

func (s *Service) handleTransfer(ctx context.Context, peer devices.Peer, session uint64, data []byte) ([]byte, error) {
	var request transferRequest
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil || !validPairID(request.Run) || decoder.Decode(new(any)) != io.EOF ||
		len(request.Data) > transferChunk || (request.Op != "offer" && (len(request.Items) != 0 ||
		len(request.Scope) != 0 || len(data) > 512<<10)) {
		return nil, errors.New("invalid transfer request")
	}
	connection, connected := devices.ConnectionContext(s.devices, session)
	if !connected {
		return nil, errors.New("the connection ended")
	}
	device := s.devices.Status()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || ctx.Err() != nil || connection.Err() != nil {
		return nil, context.Canceled
	}
	if request.Op == "offer" {
		if err := s.offerTransfer(connection, peer, session, request, device.Session == session && device.SameHost); err != nil {
			if errors.Is(err, errAutomaticApproval) {
				return json.Marshal(transferReply{Phase: "approval-needed"})
			}
			return nil, err
		}
		return json.Marshal(transferReply{Phase: s.transfer.Phase})
	}
	run := s.incoming
	if run == nil || run.session != session || run.offer.Run != request.Run ||
		s.config.Shares[run.key].Revision != run.offer.Revision {
		if request.Automatic != "" {
			share := s.config.Shares[keyFor(peer.ID, request.Pair)]
			if share.Revision != request.Revision || !share.acceptsAutomatic(request.Automatic, request.Push) {
				return json.Marshal(transferReply{Phase: "approval-needed"})
			}
		}
		return nil, errors.New("this transfer is no longer approved")
	}
	switch request.Op {
	case "state":
		return json.Marshal(transferReply{Phase: s.transfer.Phase})
	case "cancel":
		if s.transfer.Phase == "declined" {
			s.endRemote("declined", s.transfer.Message)
		} else {
			s.endRemote("cancelled", "The other device stopped this transfer.")
		}
		return json.Marshal(transferReply{})
	}
	if s.transfer.Phase != "running" {
		return nil, errors.New("the folder owner has not approved this transfer")
	}
	run.timer.Reset(45 * time.Second)
	result, err := s.receiveTransferStep(ctx, run, request)
	if err != nil {
		run.closeFile()
		// Local system errors can contain absolute paths.
		var pathError *fs.PathError
		var linkError *os.LinkError
		if errors.Is(err, fs.ErrExist) {
			err = errors.New("a destination entry already exists")
		} else if errors.As(err, &pathError) || errors.As(err, &linkError) {
			err = errors.New("the other device could not access or publish this entry")
		}
		return nil, err
	}
	return json.Marshal(result)
}

func (s *Service) offerTransfer(ctx context.Context, peer devices.Peer, session uint64, offer transferRequest, sameHost bool) error {
	if s.incoming != nil || s.outgoing != nil || s.scan != nil {
		return errors.New("the other device is busy")
	}
	key := keyFor(peer.ID, offer.Pair)
	allowed, ok := s.config.Shares[key]
	if !ok || allowed.Revision != offer.Revision {
		if offer.Automatic != "" {
			return errAutomaticApproval
		}
		return errors.New("folder approval changed; compare again")
	}
	if offer.Setup && offer.Automatic == "" || offer.Automatic != "" && !validPairID(offer.Automatic) {
		return errors.New("invalid automatic approval request")
	}
	if offer.Automatic != "" && !offer.Setup && !allowed.acceptsAutomatic(offer.Automatic, offer.Push) {
		return errAutomaticApproval
	}
	if sameHost {
		if err := allowed.Folder.CheckOverlap(offer.Scope); err != nil {
			return err
		}
	}
	var size int64
	if len(offer.Items) != 0 || !offer.Setup {
		var err error
		size, err = transferSize(offer.Items)
		if err != nil {
			return err
		}
	}
	target := peer.OS
	if offer.Push {
		target = runtime.GOOS
	}
	for _, item := range offer.Items {
		if err := item.Validate(target); err != nil {
			return err
		}
	}
	view := TransferView{ID: offer.Run, Phase: "approval", Total: len(offer.Items), Bytes: size,
		From: peer.Name, To: allowed.Folder.Path, Automatic: offer.Automatic != ""}
	lifetime := 2 * time.Minute
	if view.Automatic && !offer.Setup {
		if offer.Push {
			if err := allowed.Folder.CheckSpace(size); err != nil {
				return err
			}
		}
		view.Phase, lifetime = "running", 45*time.Second
	}
	if !offer.Push {
		view.From, view.To = allowed.Folder.Path, peer.Name
	}
	run := &remoteTransfer{offer: offer, key: key, session: session, folder: allowed.Folder, index: -1}
	expire := func(phase, message string) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.incoming == run {
			s.endRemote(phase, message)
		}
	}
	run.stop = context.AfterFunc(ctx, func() { expire("interrupted", "The device disconnected.") })
	run.timer = time.AfterFunc(lifetime, func() { expire("interrupted", "The transfer timed out.") })
	s.incoming, s.transfer = run, view
	return nil
}

func (s *Service) RespondTransfer(id string, approve bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	run := s.incoming
	if run == nil || run.offer.Run != id || s.transfer.Phase != "approval" {
		return errors.New("the transfer approval is no longer active")
	}
	if !approve {
		s.transfer.Phase, s.transfer.Message = "declined", "Transfer declined."
		return nil
	}
	if run.offer.Push {
		if err := run.folder.CheckSpace(s.transfer.Bytes); err != nil {
			s.transfer.Phase, s.transfer.Message = "declined", err.Error()
			return err
		}
	}
	if run.offer.Setup {
		share, ok := s.config.Shares[run.key]
		if !ok || share.Revision != run.offer.Revision {
			return errAutomaticApproval
		}
		share.Automatic = sharedConsent{Token: run.offer.Automatic, Push: run.offer.Push}
		next := s.copySettings()
		next.Shares[run.key] = share
		if err := s.save(next); err != nil {
			s.transfer.Phase, s.transfer.Message = "declined", err.Error()
			return err
		}
	}
	s.transfer.Phase = "running"
	run.timer.Reset(45 * time.Second)
	return nil
}

func (s *Service) receiveTransferStep(ctx context.Context, run *remoteTransfer, request transferRequest) (transferReply, error) {
	var response transferReply
	switch request.Op {
	case "skip":
		if request.Index == run.index {
			run.closeFile()
		}
		return response, nil
	case "begin":
		if request.Index < run.next || request.Index >= len(run.offer.Items) {
			return response, errors.New("entry was not approved for this transfer")
		}
		run.closeFile()
		run.index, run.next = request.Index, request.Index+1
		item := run.offer.Items[request.Index]
		s.transfer.Current = item.Path
		if item.Kind == "folder" {
			if run.offer.Push {
				return response, run.folder.CreateFolder(item)
			}
			return response, run.folder.CheckSourceFolder(item)
		}
		var err error
		if run.offer.Push {
			run.stage, err = s.stage(run.folder, item)
		} else {
			run.read, err = run.folder.OpenSource(item)
		}
		return response, err
	case "chunk", "finish":
		if request.Index != run.index || run.stage == nil && run.read == nil {
			return response, errors.New("there is no active approved file")
		}
		if request.Op == "finish" {
			defer run.closeFile()
			if run.stage != nil {
				return response, run.stage.Commit(ctx, request.Digest)
			}
			digest, err := run.read.Finish()
			return transferReply{Digest: digest}, err
		}
		if run.stage != nil {
			err := run.stage.WriteChunk(request.Data)
			if err == nil {
				s.transfer.Copied += int64(len(request.Data))
			}
			return response, err
		}
		data, err := run.read.ReadChunk(transferChunk)
		s.transfer.Copied += int64(len(data))
		return transferReply{Data: data}, err
	case "done":
		if request.Completed < 0 || request.Failed < 0 || request.Completed > s.transfer.Total ||
			request.Failed != s.transfer.Total-request.Completed || run.stage != nil || run.read != nil {
			return response, errors.New("invalid transfer result")
		}
		s.transfer.Completed, s.transfer.Failed = request.Completed, request.Failed
		s.endRemote("finished", "")
		return response, nil
	}
	return response, errors.New("unknown transfer operation")
}

func (s *Service) TransferSelection(id string, page int) ([]localfs.TransferItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.incoming == nil || s.transfer.ID != id || s.transfer.Phase != "approval" {
		return nil, errors.New("the transfer approval is no longer active")
	}
	items := s.incoming.offer.Items
	if len(items) == 0 {
		return []localfs.TransferItem{}, nil
	}
	const pageSize = 30
	if page < 0 || page > (len(items)-1)/pageSize {
		return nil, errors.New("invalid transfer selection page")
	}
	start := page * pageSize
	return items[start:min(start+pageSize, len(items))], nil
}

func (run *remoteTransfer) closeFile() {
	if run.read != nil {
		run.read.Close()
		run.read = nil
	}
	if run.stage != nil {
		run.stage.Close()
		run.stage = nil
	}
}

func (s *Service) endRemote(phase, message string) {
	run := s.incoming
	run.timer.Stop()
	run.stop()
	run.closeFile()
	s.incoming = nil
	s.transfer.Phase, s.transfer.Message = phase, message
	s.transfer.Current = ""
	s.rememberTransfer()
}
