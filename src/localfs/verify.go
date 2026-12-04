package localfs

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

func probeDestination(root *os.Root, relative string) (status, string) {
	name, err := filepath.Localize(relative)
	if err != nil {
		return skipped, "The destination cannot represent this path"
	}
	_, err = root.Lstat(name)
	switch {
	case err == nil:
		return conflict, "The destination path is already occupied"
	case errors.Is(err, fs.ErrNotExist):
		return missing, ""
	default:
		return skipped, "The destination path could not be checked"
	}
}

func verifyFiles(ctx context.Context, roots [2]*os.Root, source, destination Entry) (bool, error) {
	left, err := hashFile(ctx, roots[0], source)
	if err != nil {
		return false, err
	}
	right, err := hashFile(ctx, roots[1], destination)
	return left == right, err
}

func hashFile(ctx context.Context, root *os.Root, entry Entry) ([sha256.Size]byte, error) {
	var digest [sha256.Size]byte
	if err := ctx.Err(); err != nil {
		return digest, err
	}
	name, err := filepath.Localize(entry.Path)
	if err != nil {
		return digest, err
	}
	check := func(info fs.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || isLink(info) || !os.SameFile(entry.info, info) ||
			info.Size() != entry.Size || !info.ModTime().Equal(entry.Modified) {
			return errors.New("file changed after scanning")
		}
		return nil
	}
	if err := check(root.Lstat(name)); err != nil {
		return digest, err
	}
	file, err := openForHash(root, name)
	if err != nil {
		return digest, err
	}
	defer file.Close()
	if err := check(file.Stat()); err != nil {
		return digest, err
	}
	hasher := sha256.New()
	var buffer [64 * 1024]byte
	var read int64
	for {
		if err := ctx.Err(); err != nil {
			return digest, err
		}
		n, err := file.Read(buffer[:])
		read += int64(n)
		if read > entry.Size {
			return digest, errors.New("file grew during verification")
		}
		hasher.Write(buffer[:n])
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return digest, err
		}
	}
	if read != entry.Size {
		return digest, errors.New("file size changed during verification")
	}
	if err := check(file.Stat()); err != nil {
		return digest, err
	}
	if err := check(root.Lstat(name)); err != nil {
		return digest, err
	}
	hasher.Sum(digest[:0])
	return digest, ctx.Err()
}
