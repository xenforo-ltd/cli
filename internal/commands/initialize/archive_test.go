package initialize

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

func TestUnpackBackup(t *testing.T) {
	archive := func(extra string, kind byte) []byte {
		t.Helper()
		var b bytes.Buffer
		gz := gzip.NewWriter(&b)
		tw := tar.NewWriter(gz)
		for _, name := range []string{"./", "./database/latest.sql", "./upload/src/config.override.php", "./upload/internal_data/code_cache/evil.php", "./upload/data/avatars/avatar.jpg", "./upload/internal_data/attachments/a.data", extra} {
			h := tar.Header{Name: name, Typeflag: tar.TypeReg, Size: 4, Mode: 0777}
			if name == "./" {
				h.Typeflag = tar.TypeDir
				h.Size = 0
			}
			if name == extra {
				h.Typeflag = kind
				if kind == tar.TypeSymlink {
					h.Size = 0
					h.Linkname = "../outside"
				}
			}
			if err := tw.WriteHeader(&h); err != nil {
				t.Fatal(err)
			}
			if h.Size > 0 {
				if _, err := tw.Write([]byte("test")); err != nil {
					t.Fatal(err)
				}
			}
		}
		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}
		if err := gz.Close(); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	target := t.TempDir()
	var dump bytes.Buffer
	data := archive("./README.txt", tar.TypeReg)
	if err := unpackBackup(bytes.NewReader(data), int64(len(data)), target, &dump); err != nil {
		t.Fatal(err)
	}
	if dump.String() != "test" {
		t.Fatal("missing SQL")
	}
	for _, f := range []string{"data/avatars/avatar.jpg", "internal_data/attachments/a.data"} {
		if content, err := os.ReadFile(filepath.Join(target, f)); err != nil || string(content) != "test" {
			t.Errorf("missing %s", f)
		}
	}
	for _, f := range []string{"database/latest.sql", "src/config.override.php", "internal_data/code_cache/evil.php"} {
		if _, err := os.Stat(filepath.Join(target, f)); !os.IsNotExist(err) {
			t.Errorf("unexpected %s", f)
		}
	}
	for _, bad := range [][]byte{data[:len(data)-5], archive("./upload/data/../../x", tar.TypeReg), archive("upload/data/link", tar.TypeSymlink), archive("database/latest.sql", tar.TypeReg)} {
		if err := unpackBackup(bytes.NewReader(bad), int64(len(bad)), t.TempDir(), &dump); err == nil {
			t.Error("invalid archive accepted")
		}
	}
}

func TestSnapshotVersions(t *testing.T) {
	if _, _, err := snapshotProducts("XF\t2031470", 2031570); err == nil {
		t.Fatal("older database accepted")
	}
	products, versions, err := snapshotProducts("XF\t2031570\nXFMG\t902031570\nXFRM\t2031570\nXFES\t2031570", 2031570)
	if err != nil || len(products) != 3 || versions["xfmg"] != 902031570 || versions["xfresource"] != 2031570 || versions["xfes"] != 2031570 {
		t.Fatalf("%v %v %v", products, versions, err)
	}
}
