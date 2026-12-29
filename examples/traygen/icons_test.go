// examples/traygen/icons_test.go

package main

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"image/png"
	"io"
	"io/fs"
	"runtime"
	"testing"
)

func TestEveryTrayIconUsesNativeBitmap(t *testing.T) {
	for _, status := range []Status{StatusIdle, StatusRunning, StatusError} {
		for _, dark := range []bool{false, true} {
			data, err := Icon(dark, status)
			if err != nil {
				t.Fatalf("Icon(%v, %s): %v", dark, status, err)
			}
			if err := nativeBitmap(data); err != nil {
				t.Fatalf("Icon(%v, %s): %v", dark, status, err)
			}
		}
	}
}

func nativeBitmap(data []byte) error {
	if runtime.GOOS == "windows" {
		if len(data) < 6 || binary.LittleEndian.Uint16(data[2:]) != 1 || binary.LittleEndian.Uint16(data[4:]) != 6 {
			return errors.New("not a six-resolution ICO")
		}
		return nil
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("not a PNG: %w", err)
	}
	want := 32
	if runtime.GOOS == "darwin" {
		want = 44
	}
	if b := img.Bounds(); b.Dx() != want || b.Dy() != want {
		return fmt.Errorf("%dx%d, want %dx%d", b.Dx(), b.Dy(), want, want)
	}
	return nil
}

func TestEveryTrayStatePublishesLinuxSVGAndBitmapFallback(t *testing.T) {
	for _, status := range []Status{StatusIdle, StatusRunning, StatusError} {
		for _, dark := range []bool{false, true} {
			icons := ForStatus(status)
			files, name, err := icons.ThemedIcon(dark)
			if err != nil {
				t.Fatal(err)
			}
			if err := themeFolders(files, name); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if _, err := icons.Icon(dark); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func themeFolders(files fs.FS, name string) error {
	for _, path := range []string{name + ".svg", "scalable/status/" + name + ".svg", "22x22/status/" + name + ".svg"} {
		data, err := fs.ReadFile(files, path)
		if err != nil {
			return err
		}
		root, err := hasSVGRoot(data)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if !root {
			return fmt.Errorf("%s has no SVG root", path)
		}
	}
	_, err := fs.ReadFile(files, "index.theme")
	return err
}

func hasSVGRoot(data []byte) (bool, error) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	root := false
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			return root, nil
		}
		if err != nil {
			return false, err
		}
		if start, ok := token.(xml.StartElement); ok && start.Name.Local == "svg" {
			root = true
		}
	}
}
