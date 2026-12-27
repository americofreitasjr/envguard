package main

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

const janela = "../../janela"

// T301: the resources in the repository are the ones made from the icons.
func TestT301SysoUpToDate(t *testing.T) {
	pngs, err := readIcons(filepath.Join(janela, "icone"))
	if err != nil {
		t.Fatal(err)
	}
	for i, p := range pngs {
		c, err := png.DecodeConfig(bytes.NewReader(p))
		if err != nil || c.Width != sizes[i] || c.Height != sizes[i] {
			t.Errorf("ícone de %d: %dx%d, %v", sizes[i], c.Width, c.Height, err)
		}
	}
	for name, a := range arches {
		got, err := os.ReadFile(sysoPath(janela, name))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, object(a, pngs)) {
			t.Errorf("%s desatualizado: rode go run ./cmd/iconesyso", sysoPath(janela, name))
		}
	}
}

// T301: the group the window asks for is in the object, and its entries point
// to the icons.
func TestT301ObjectHasTheIcon(t *testing.T) {
	pngs, err := readIcons(filepath.Join(janela, "icone"))
	if err != nil {
		t.Fatal(err)
	}
	for name, a := range arches {
		f, err := pe.NewFile(bytes.NewReader(object(a, pngs)))
		if err != nil {
			t.Fatal(name, err)
		}
		if f.Machine != a.machine || len(f.Sections) != 1 || f.Sections[0].Name != ".rsrc" {
			t.Fatalf("%s: %+v", name, f.FileHeader)
		}
		if got := len(f.Sections[0].Relocs); got != len(pngs)+1 {
			t.Errorf("%s: %d endereços a ajustar, quero %d", name, got, len(pngs)+1)
		}
		s, err := f.Sections[0].Data()
		if err != nil {
			t.Fatal(err)
		}
		if got := find(s, rtGroupIcon, groupID); !bytes.Equal(got, group(pngs)) {
			t.Errorf("%s: o grupo %d não está no lugar", name, groupID)
		}
		for i, p := range pngs {
			if got := find(s, rtIcon, uint32(i+1)); !bytes.Equal(got, p) {
				t.Errorf("%s: ícone %d não está no lugar", name, i+1)
			}
		}
	}
}

func TestRunWritesTheFiles(t *testing.T) {
	dir := t.TempDir()
	if err := run(dir); err == nil {
		t.Error("sem os ícones, deveria falhar")
	}
	if err := os.CopyFS(filepath.Join(dir, "icone"), os.DirFS(filepath.Join(janela, "icone"))); err != nil {
		t.Fatal(err)
	}
	if err := run(dir); err != nil {
		t.Fatal(err)
	}
	for name := range arches {
		if _, err := os.Stat(sysoPath(dir, name)); err != nil {
			t.Error(err)
		}
	}
}

// find walks type → id → language and returns the data, or nil.
func find(s []byte, typ, id uint32) []byte {
	u32 := func(o uint32) uint32 { return binary.LittleEndian.Uint32(s[o:]) }
	next := func(dir, want uint32) uint32 {
		for i := uint32(0); i < uint32(binary.LittleEndian.Uint16(s[dir+14:])); i++ {
			if e := dir + 16 + 8*i; u32(e) == want {
				return u32(e+4) &^ 0x80000000
			}
		}
		return 0
	}
	ids := next(0, typ)
	if ids == 0 {
		return nil
	}
	lang := next(ids, id)
	if lang == 0 {
		return nil
	}
	data := next(lang, langNeutral)
	return s[u32(data) : u32(data)+u32(data+4)]
}
