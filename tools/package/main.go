package main

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

func main() {
	files := []string{
		"clipshrink.exe",
		"clipshrink-cli.exe",
		"ffmpeg.exe",
		"ffprobe.exe",
	}
	for _, f := range files {
		if st, err := os.Stat(f); err != nil || st.IsDir() {
			fmt.Fprintf(os.Stderr, "missing required bundle file %q\n", f)
			os.Exit(1)
		}
	}

	if err := os.MkdirAll("dist", 0o755); err != nil {
		panic(err)
	}
	outPath := filepath.Join("dist", "ClipShrink-win-x64.zip")
	outFile, err := os.Create(outPath)
	if err != nil {
		panic(err)
	}
	defer outFile.Close()

	zw := zip.NewWriter(outFile)
	for _, name := range files {
		if err := addFileToZip(zw, name); err != nil {
			panic(err)
		}
	}
	if err := zw.Close(); err != nil {
		panic(err)
	}
	st, _ := os.Stat(outPath)
	fmt.Printf("created %s (%d bytes)\n", outPath, st.Size())
}

func addFileToZip(zw *zip.Writer, path string) error {
	src, err := os.Open(path)
	if err != nil {
		return err
	}
	defer src.Close()

	info, err := src.Stat()
	if err != nil {
		return err
	}
	hdr, err := zip.FileInfoHeader(info)
	if err != nil {
		return err
	}
	hdr.Name = filepath.Base(path)
	hdr.Method = zip.Deflate

	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, src)
	return err
}
