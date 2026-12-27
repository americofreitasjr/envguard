// Command iconesyso writes the icon of the window program as Windows
// resources (janela/icone_windows_<arch>.syso), which the Go linker puts in
// envguard-janela.exe. Without them the taskbar shows a generic icon.
//
//	go run ./cmd/iconesyso
//
// Run it again after changing janela/icone/*.png (drawn from assets/logo.svg).
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
)

// sizes are the icons in janela/icone: the taskbar and the title bar pick one
// by the screen scale.
var sizes = []int{16, 20, 24, 32, 40, 48, 64, 256}

// groupID is the icon the window asks for (AppIconID of Wails).
const groupID = 3

const (
	rtIcon      = 3
	rtGroupIcon = 14
	langNeutral = 0
)

// arch is what changes in the object file between the processors.
type arch struct {
	machine uint16
	reloc   uint16 // IMAGE_REL_*_ADDR32NB
}

var arches = map[string]arch{
	"amd64": {0x8664, 0x0003},
	"arm64": {0xAA64, 0x0002},
}

func main() {
	if err := run("janela"); err != nil {
		fmt.Fprintln(os.Stderr, "iconesyso:", err)
		os.Exit(1)
	}
}

func run(dir string) error {
	pngs, err := readIcons(filepath.Join(dir, "icone"))
	if err != nil {
		return err
	}
	for name, a := range arches {
		if err := os.WriteFile(sysoPath(dir, name), object(a, pngs), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func sysoPath(dir, goarch string) string {
	return filepath.Join(dir, "icone_windows_"+goarch+".syso")
}

func readIcons(dir string) ([][]byte, error) {
	var pngs [][]byte
	for _, n := range sizes {
		b, err := os.ReadFile(filepath.Join(dir, strconv.Itoa(n)+".png"))
		if err != nil {
			return nil, err
		}
		pngs = append(pngs, b)
	}
	return pngs, nil
}

// group is the RT_GROUP_ICON resource: the list of sizes, each pointing to
// its RT_ICON by id (1, 2, …).
func group(pngs [][]byte) []byte {
	var b bytes.Buffer
	put(&b, uint16(0), uint16(1), uint16(len(pngs)))
	for i, p := range pngs {
		side := uint8(sizes[i]) // 256 is written as 0
		put(&b, side, side, uint8(0), uint8(0), uint16(1), uint16(32), uint32(len(p)), uint16(i+1))
	}
	return b.Bytes()
}

// object is a COFF file with one .rsrc section: type → id → language → data.
func object(a arch, pngs [][]byte) []byte {
	const dirSize, entrySize, dataSize = 16, 8, 16
	n := len(pngs)
	datas := append(append([][]byte{}, pngs...), group(pngs))

	// Offsets of each part of the tree, in order.
	iconIDs := dirSize + 2*entrySize
	groupIDs := iconIDs + dirSize + n*entrySize
	langs := groupIDs + dirSize + entrySize
	entries := langs + (n+1)*(dirSize+entrySize)
	first := align(entries+(n+1)*dataSize, 8)

	const sub = 0x80000000 // the entry points to another directory
	var s bytes.Buffer
	dir := func(count int) { put(&s, uint32(0), uint32(0), uint16(0), uint16(0), uint16(0), uint16(count)) }
	dir(2)
	put(&s, uint32(rtIcon), uint32(sub|iconIDs), uint32(rtGroupIcon), uint32(sub|groupIDs))
	lang := func(i int) uint32 { return uint32(sub | (langs + i*(dirSize+entrySize))) }
	dir(n)
	for i := range pngs {
		put(&s, uint32(i+1), lang(i))
	}
	dir(1)
	put(&s, uint32(groupID), lang(n))
	for i := range datas {
		dir(1)
		put(&s, uint32(langNeutral), uint32(entries+i*dataSize))
	}
	off := first
	for _, d := range datas {
		put(&s, uint32(off), uint32(len(d)), uint32(0), uint32(0))
		off = align(off+len(d), 8)
	}
	for _, d := range datas {
		s.Write(make([]byte, align(s.Len(), 8)-s.Len()))
		s.Write(d)
	}
	s.Write(make([]byte, align(s.Len(), 8)-s.Len()))

	const header, section = 20, 40
	relocs := header + section + s.Len()
	symbols := relocs + len(datas)*10
	var o bytes.Buffer
	put(&o, a.machine, uint16(1), uint32(0), uint32(symbols), uint32(1), uint16(0), uint16(0))
	name := [8]byte{'.', 'r', 's', 'r', 'c'}
	put(&o, name, uint32(0), uint32(0), uint32(s.Len()), uint32(header+section), uint32(relocs), uint32(0),
		uint16(len(datas)), uint16(0), uint32(0x40000040)) // initialized data, readable
	o.Write(s.Bytes())
	// Each data entry starts with the address of its data: the linker adds
	// where the section landed.
	for i := range datas {
		put(&o, uint32(entries+i*dataSize), uint32(0), a.reloc)
	}
	put(&o, name, uint32(0), uint16(1), uint16(0), uint8(3), uint8(0)) // the section symbol
	put(&o, uint32(4))                                                 // empty string table
	return o.Bytes()
}

func align(n, to int) int { return (n + to - 1) / to * to }

func put(b *bytes.Buffer, vs ...any) {
	for _, v := range vs {
		_ = binary.Write(b, binary.LittleEndian, v)
	}
}
