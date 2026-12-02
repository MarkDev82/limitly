package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	maxArchive   = 64 << 20
	maxBinary    = 128 << 20
	maxUnpacked  = 256 << 20
	maxEntries   = 64
	maxChecksums = 64 << 10
)

// exeName is the binary inside the archive and the name candidates get.
func exeName(goos string) string {
	if goos == "windows" {
		return "limitly.exe"
	}
	return "limitly"
}

// extractBinary writes the limitly executable found in archive into dir and returns its path.
// Only an entry named exactly like the executable at the root is taken; every entry counts
// towards the total size and entry limits (skipped tar entries are inflated too).
func extractBinary(archive []byte, goos, dir string) (string, error) {
	var src io.Reader
	var err error
	if goos == "windows" {
		src, err = zipEntry(archive)
	} else {
		src, err = tarEntry(archive)
	}
	if err != nil {
		return "", err
	}
	ext := ""
	if goos == "windows" {
		ext = ".exe"
	}
	out := filepath.Join(dir, fmt.Sprintf("limitly.update-%d%s", os.Getpid(), ext))
	f, err := os.OpenFile(out, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return "", err
	}
	n, err := io.Copy(f, io.LimitReader(src, maxBinary+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > maxBinary {
		err = errors.New("executable in the archive is too large")
	}
	if err == nil && n == 0 {
		err = errors.New("executable in the archive is empty")
	}
	if err != nil {
		os.Remove(out)
		return "", err
	}
	return out, nil
}

func zipEntry(archive []byte) (io.Reader, error) {
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, err
	}
	if len(zr.File) > maxEntries {
		return nil, errors.New("archive has too many entries")
	}
	var total uint64
	var want *zip.File
	for _, f := range zr.File {
		total += f.UncompressedSize64
		if f.Name == "limitly.exe" && !f.FileInfo().IsDir() && f.Mode()&os.ModeSymlink == 0 {
			want = f
		}
	}
	if total > maxUnpacked {
		return nil, errors.New("archive unpacks to too much data")
	}
	if want == nil {
		return nil, errors.New("limitly.exe is missing from the archive")
	}
	return want.Open()
}

func tarEntry(archive []byte) (io.Reader, error) {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(io.LimitReader(gz, maxUnpacked+1))
	for i := 0; ; i++ {
		if i >= maxEntries {
			return nil, errors.New("archive has too many entries")
		}
		h, err := tr.Next()
		if err == io.EOF {
			return nil, errors.New("limitly is missing from the archive")
		}
		if err != nil {
			return nil, err
		}
		if h.Name == "limitly" && h.Typeflag == tar.TypeReg {
			if h.Size > maxBinary {
				return nil, errors.New("executable in the archive is too large")
			}
			// read it now: the limit above bounds the whole inflated stream
			var buf bytes.Buffer
			if _, err := io.Copy(&buf, tr); err != nil {
				return nil, err
			}
			return &buf, nil
		}
		if strings.Contains(h.Name, "..") {
			continue
		}
	}
}
