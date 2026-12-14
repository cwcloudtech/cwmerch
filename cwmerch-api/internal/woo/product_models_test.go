package woo

import (
	"encoding/binary"
	"testing"
)

func TestIsGLB(t *testing.T) {
	glb := make([]byte, 20)
	copy(glb, "glTF")
	binary.LittleEndian.PutUint32(glb[4:], 2)
	binary.LittleEndian.PutUint32(glb[8:], 20)
	if !isGLB(glb) {
		t.Error("a glTF 2.0 binary refused")
	}
	v1 := append([]byte(nil), glb...)
	binary.LittleEndian.PutUint32(v1[4:], 1)
	long := append([]byte(nil), glb...)
	binary.LittleEndian.PutUint32(long[8:], 99)
	for name, b := range map[string][]byte{"glTF 1": v1, "truncated": long, "png": []byte("\x89PNG\r\n\x1a\n0000"), "short": []byte("glTF")} {
		if isGLB(b) {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestFileIDs(t *testing.T) {
	s := &Store{APIBase: "https://api.shop.tn/"}
	a := Appearance{Logo: &Image{ID: 7, Src: "https://api.shop.tn/v1/files/12/logo.png"}, Favicon: "https://other.tn/v1/files/13/f.png",
		Banner: Banner{Slides: []Slide{{Image: "https://api.shop.tn/v1/files/14/s.jpg", MobileImage: "https://api.shop.tn/v1/files/12/logo.png"}}}}
	got := sortedIDs(s.fileIDs(a))
	if len(got) != 2 || got[0] != 12 || got[1] != 14 {
		t.Fatalf("fileIDs: %v", got)
	}
	if ids := (&Store{}).fileIDs(a); len(ids) != 0 {
		t.Fatalf("no API base: %v", ids)
	}
}

func TestNotIn(t *testing.T) {
	if c, a := notIn("post_id", nil); c != "" || a != nil {
		t.Fatal("empty")
	}
	if c, a := notIn("post_id", []uint64{3, 4}); c != " AND post_id NOT IN (?, ?)" || len(a) != 2 {
		t.Fatalf("%q %v", c, a)
	}
}
