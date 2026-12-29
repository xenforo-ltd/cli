package initialize

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// unpackBackup restores member uploads only. The SQL stream goes outside the
// web root. Never overlay the project's configuration, executable code, or caches.
func unpackBackup(src io.Reader, size int64, target string, sql io.Writer) error {
	limited := &io.LimitedReader{R: src, N: size}
	gz, err := gzip.NewReader(limited)
	if err != nil {
		return err
	}
	defer gz.Close()
	root, err := os.OpenRoot(target)
	if err != nil {
		return err
	}
	defer root.Close()
	tr := tar.NewReader(gz)
	found := false
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		name := strings.TrimPrefix(h.Name, "./")
		if name == "" || name == "." {
			continue
		}
		if !filepath.IsLocal(name) || strings.Contains(name, "\\") || path.Clean(name) != strings.TrimSuffix(name, "/") {
			return fmt.Errorf("unsafe Cloud archive path %q", name)
		}
		if h.Typeflag == tar.TypeDir {
			continue
		}
		if h.Typeflag != tar.TypeReg {
			return fmt.Errorf("unsupported Cloud archive entry %q", name)
		}
		if name == "database/latest.sql" {
			if found || h.Size == 0 {
				return fmt.Errorf("invalid Cloud database dump")
			}
			if _, err := io.Copy(sql, tr); err != nil {
				return err
			}
			found = true
			continue
		}
		rel, ok := strings.CutPrefix(name, "upload/")
		if !ok {
			continue
		}
		lower := strings.ToLower(rel)
		if !strings.HasPrefix(rel, "data/") && !strings.HasPrefix(rel, "internal_data/") {
			continue
		}
		executable := strings.Contains(lower, ".php") || strings.Contains(lower, ".phtml")
		runtime := strings.HasPrefix(lower, "internal_data/code_cache/") || strings.HasPrefix(lower, "internal_data/temp/") || strings.HasPrefix(lower, "internal_data/database/")
		if executable || runtime || strings.Contains(rel, "/.") {
			continue
		}
		if err := root.MkdirAll(path.Dir(rel), 0755); err != nil {
			return err
		}
		f, err := root.OpenFile(rel, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		if err != nil {
			return err
		}
		_, err = io.Copy(f, tr)
		closeErr := f.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
	}
	// tar may end before gzip's checksum.
	if _, err := io.Copy(io.Discard, gz); err != nil {
		return err
	}
	if !found || limited.N != 0 {
		return fmt.Errorf("incomplete Cloud backup or missing database/latest.sql")
	}
	return nil
}
