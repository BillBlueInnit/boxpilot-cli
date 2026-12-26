package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"testing"
)

func TestExtract(t *testing.T) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	w, _ := z.Create("dir/box.exe")
	w.Write([]byte("verified"))
	z.Close()
	b, e := Extract(buf.Bytes(), "box.exe", true)
	if e != nil || string(b) != "verified" {
		t.Fatal(e)
	}
	buf.Reset()
	g := gzip.NewWriter(&buf)
	tw := tar.NewWriter(g)
	tw.WriteHeader(&tar.Header{Name: "dir/sing-box", Typeflag: tar.TypeReg, Mode: 0755, Size: 2})
	tw.Write([]byte("ok"))
	tw.Close()
	g.Close()
	if b, e = Extract(buf.Bytes(), "sing-box", false); e != nil || string(b) != "ok" {
		t.Fatal(e)
	}
	if _, e = Download(t.Context(), Asset{}, "", false); e == nil {
		t.Fatal("missing checksum allowed")
	}
}
