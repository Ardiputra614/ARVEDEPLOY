package artifact

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// PackageDirectory creates a deterministic .tar.gz from a build output
// directory and returns the SHA-256 hex digest of the archive. Only regular
// files and directories are accepted; symlinks, hardlinks, and device nodes are
// rejected so a compromised build cannot smuggle links into a release.
func PackageDirectory(srcDir, archivePath string, maxArchiveBytes int64) (string, error) {
	info, err := os.Stat(srcDir)
	if err != nil {
		return "", fmt.Errorf("build output not found: %w", err)
	}
	if !info.IsDir() {
		return "", errors.New("build output is not a directory")
	}
	if err := os.MkdirAll(filepath.Dir(archivePath), 0o750); err != nil {
		return "", err
	}

	out, err := os.OpenFile(archivePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	gz := gzip.NewWriter(io.MultiWriter(out, hash))
	tw := tar.NewWriter(gz)

	walkErr := filepath.WalkDir(srcDir, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == srcDir {
			return nil
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		if rel == "." || strings.HasPrefix(rel, "..") {
			return fmt.Errorf("%w: %s", ErrPathTraversal, rel)
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: symlink %s", ErrUnsafeLink, rel)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		hdr := &tar.Header{
			Name:    name,
			Mode:    int64(info.Mode().Perm()),
			ModTime: info.ModTime(),
			Uid:     0,
			Gid:     0,
			Format:  tar.FormatPAX,
		}
		switch {
		case d.IsDir():
			hdr.Typeflag = tar.TypeDir
			hdr.Name += "/"
			return tw.WriteHeader(hdr)
		case info.Mode().IsRegular():
			if info.Size() > MaxTotalExtractedSize {
				return fmt.Errorf("%w: %s exceeds size limit", ErrRatioExceeded, rel)
			}
			hdr.Typeflag = tar.TypeReg
			hdr.Size = info.Size()
			if err := tw.WriteHeader(hdr); err != nil {
				return err
			}
			f, err := os.Open(path)
			if err != nil {
				return err
			}
			n, copyErr := io.CopyN(tw, f, info.Size())
			closeErr := f.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
			if n != info.Size() {
				return fmt.Errorf("short read while packaging %s", rel)
			}
			return nil
		default:
			return fmt.Errorf("%w: non-regular file %s", ErrUnsupportedType, rel)
		}
	})
	if walkErr == nil {
		walkErr = tw.Close()
	} else {
		_ = tw.Close()
	}
	if closeErr := gz.Close(); walkErr == nil {
		walkErr = closeErr
	}
	if closeErr := out.Close(); walkErr == nil {
		walkErr = closeErr
	}
	if walkErr != nil {
		_ = os.Remove(archivePath)
		return "", walkErr
	}

	stat, err := os.Stat(archivePath)
	if err != nil {
		_ = os.Remove(archivePath)
		return "", err
	}
	if maxArchiveBytes > 0 && stat.Size() > maxArchiveBytes {
		_ = os.Remove(archivePath)
		return "", fmt.Errorf("%w: packaged artifact %d exceeds limit %d", ErrRatioExceeded, stat.Size(), maxArchiveBytes)
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// CountTree returns the number of regular files and total size below root
// without following symlinks. It is used to reject oversized build output
// before it is copied or packaged.
func CountTree(root string) (files int, bytes int64, err error) {
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == root {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: symlink %s", ErrUnsafeLink, path)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Mode().IsRegular() {
			files++
			bytes += info.Size()
		}
		if files > MaxFileCount {
			return fmt.Errorf("%w: file count exceeds %d", ErrRatioExceeded, MaxFileCount)
		}
		if bytes > MaxTotalExtractedSize {
			return fmt.Errorf("%w: total size exceeds limit", ErrRatioExceeded)
		}
		return nil
	})
	return files, bytes, err
}
