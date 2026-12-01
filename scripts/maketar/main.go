// Command maketar writes a .tar.gz with sane unix permissions.
//
// The release script runs on Windows, whose tar stores every file as 0666 (so
// the binary would not be executable) and every directory as 0777. This helper
// writes the archive itself: 0755 for the binary, 0644 for everything else,
// root ownership, flat layout.
//
//	maketar <out.tar.gz> <binary-name> <file>...
package main

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

func main() {
	if len(os.Args) < 4 {
		fmt.Fprintln(os.Stderr, "usage: maketar <out.tar.gz> <binary-name> <file>...")
		os.Exit(2)
	}
	if err := run(os.Args[1], os.Args[2], os.Args[3:]); err != nil {
		fmt.Fprintln(os.Stderr, "maketar:", err)
		os.Exit(1)
	}
}

func run(out, binary string, files []string) error {
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewWriterLevel(f, gzip.BestCompression)
	if err != nil {
		return err
	}
	tw := tar.NewWriter(gz)

	for _, path := range files {
		fi, err := os.Stat(path)
		if err != nil {
			return err
		}
		name := filepath.Base(path)
		mode := int64(0o644)
		if name == binary {
			mode = 0o755
		}
		if err := tw.WriteHeader(&tar.Header{
			Typeflag: tar.TypeReg,
			Name:     name,
			Mode:     mode,
			Size:     fi.Size(),
			ModTime:  fi.ModTime(),
			Format:   tar.FormatPAX,
		}); err != nil {
			return err
		}
		src, err := os.Open(path)
		if err != nil {
			return err
		}
		_, err = io.Copy(tw, src)
		src.Close()
		if err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	if err := gz.Close(); err != nil {
		return err
	}
	return f.Close()
}
