// Command pack preserves the executable bit when cross-compiling on Windows.
package main

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

func pack(src, dest string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dest)
	if err != nil {
		return err
	}
	archive := zip.NewWriter(out)
	header := zip.FileHeader{Name: filepath.Base(src), Method: zip.Deflate}
	header.SetMode(0755)
	entry, err := archive.CreateHeader(&header)
	if err == nil {
		_, err = io.Copy(entry, in)
	}
	if err == nil {
		var license []byte
		license, err = os.ReadFile("LICENSE")
		if err == nil {
			entry, err = archive.Create("LICENSE")
			if err == nil {
				_, err = entry.Write(license)
			}
		}
	}
	zipErr := archive.Close()
	fileErr := out.Close()
	if err != nil {
		return err
	}
	if zipErr != nil {
		return zipErr
	}
	return fileErr
}

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: pack binary archive.zip")
		os.Exit(2)
	}
	if err := pack(os.Args[1], os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
