package builder_test

import (
	"archive/tar"
	"compress/gzip"
	"io"
	"io/fs"
	"naoking158/go-build-emacs/builder"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cockroachdb/errors"
	"github.com/stretchr/testify/assert"
)

func TestBuilder_DownloadFile(t *testing.T) {
	is := assert.New(t)

	fileContent := "this is file content"
	workDir := t.TempDir()

	mux := http.NewServeMux()
	mux.Handle("/test", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, err := io.WriteString(w, fileContent)
		if err != nil {
			is.Failf("unexpected error", "failed to write response: %v", err)
		}
	}))
	mux.Handle("/already-exists-file", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	ts := httptest.NewServer(mux)
	defer ts.Close()

	t.Run("valid url", func(t *testing.T) {
		fileURL, err := url.JoinPath(ts.URL, "test")
		is.NoError(err)

		filePath := path.Join(workDir, "test")
		destPath, err := builder.DownloadFile(t.Context(), fileURL, filePath)
		is.NoError(err)
		is.Equal(filePath, destPath)

		content, err := os.ReadFile(destPath)
		is.NoError(err)
		is.Equal(fileContent, string(content))
	})

	t.Run("invalid: not found", func(t *testing.T) {
		fileURL, err := url.JoinPath(ts.URL, "not-found")
		is.NoError(err)

		_, err = builder.DownloadFile(t.Context(), fileURL, "")
		is.Contains(err.Error(), "404")
	})

	t.Run("no download if the file already exists", func(t *testing.T) {
		existFileContent := "This file already exists."
		fileName := "already-exists-file"
		filePath := path.Join(workDir, fileName)

		out, err := os.Create(filePath)
		if err != nil {
			is.Failf("unexpected error", "failed to create file: %v", err)
		}
		if _, err := io.WriteString(out, existFileContent); err != nil {
			is.Failf("unexpected error", "failed to write to file: %v", err)
		}
		_ = out.Close()

		fileURL, err := url.JoinPath(ts.URL, fileName)
		is.NoError(err)

		destPath, err := builder.DownloadFile(t.Context(), fileURL, filePath)
		is.NoError(err)
		is.Equal(filePath, destPath)

		content, err := os.ReadFile(destPath)
		is.NoError(err)
		is.Equal(existFileContent, string(content))
	})
}

func TestBuilder_ExtractTarball(t *testing.T) {
	is := assert.New(t)

	workDir := t.TempDir()
	tarballPath, err := helperToPrepareTarball(workDir)
	is.NoError(err)

	targetPath := path.Join(workDir, "extracted")
	extractedFilePath, err := builder.ExtractTarball(t.Context(), tarballPath, targetPath)
	is.NoError(err)

	expected := path.Join(targetPath, "dir")
	is.Equal(expected, extractedFilePath)

	// Verify extracted files
	ok, err := verifyTestFiles(targetPath)
	is.NoError(err)
	is.True(ok)
}

// func TestBuilder_DownloadEmacsTarball(t *testing.T) {
// 	is := assert.New(t)

// 	workDir := t.TempDir()
// 	content := "This is test file."

// 	mux := http.NewServeMux()
// 	mux.Handle("/test", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
// 		if _, err := w.Write([]byte(content)); err != nil {
// 			is.FailNow("unexpected error", "failed to write response: %v", err)
// 		}
// 	}))
// 	ts := httptest.NewServer(mux)
// 	defer ts.Close()
// }

func createTestFiles(workDir string) (string, error) {
	// dir
	// |- AAA
	// |    |- aaa.txt
	// |    `- BBB
	// |        `- bbb.txt
	// `- CCC
	//    `- ccc.txt
	type testFile struct {
		dir     string
		name    string
		content string
	}

	testFilePath := path.Join(workDir, "dir")
	A := path.Join(testFilePath, "AAA")
	B := path.Join(A, "BBB")
	C := path.Join(testFilePath, "CCC")

	testFiles := []testFile{
		{
			dir:     A,
			name:    "aaa.txt",
			content: "aaa",
		},
		{
			dir:     B,
			name:    "bbb.txt",
			content: "bbb",
		},
		{
			dir:     C,
			name:    "ccc.txt",
			content: "ccc",
		},
	}

	for _, f := range testFiles {
		if err := os.MkdirAll(f.dir, os.ModePerm); err != nil {
			return "", errors.Wrapf(err, "failed to create directory %s", f.dir)
		}

		out, err := os.Create(path.Join(f.dir, f.name))
		if err != nil {
			return "", errors.Wrapf(err, "failed to create file %s", path.Join(f.dir, f.name))
		}
		if _, err := io.WriteString(out, f.content); err != nil {
			return "", errors.Wrapf(err, "failed to write to file %s", path.Join(f.dir, f.name))
		}
		_ = out.Close()
	}

	return testFilePath, nil
}

func verifyTestFiles(workDir string) (bool, error) {
	expectedFiles := []struct {
		relativePath string
		content      string
	}{
		{"dir/AAA/aaa.txt", "aaa"},
		{"dir/AAA/BBB/bbb.txt", "bbb"},
		{"dir/CCC/ccc.txt", "ccc"},
	}

	for _, ef := range expectedFiles {
		filePath := path.Join(workDir, ef.relativePath)
		if _, err := os.Stat(filePath); err != nil {
			return false, errors.Wrapf(err, "file %s does not exist", filePath)
		}

		if err := func() error {
			f, err := os.Open(filePath)
			if err != nil {
				return errors.Wrapf(err, "failed to open file %s", filePath)
			}
			defer func() { _ = f.Close() }()

			contentByte, err := io.ReadAll(f)
			if err != nil {
				return errors.Wrapf(err, "failed to read file %s", filePath)
			}

			if ef.content != string(contentByte) {
				return errors.Newf("file content mismatch for %s: expected %s, got %s", filePath, ef.content, string(contentByte))
			}

			return nil
		}(); err != nil {
			return false, errors.WithStack(err)
		}
	}

	return true, nil
}

func TestCreateTestFiles(t *testing.T) {
	is := assert.New(t)

	workDir := t.TempDir()
	_, err := createTestFiles(workDir)
	is.NoError(err)

	ok, err := verifyTestFiles(workDir)
	is.NoError(err)
	is.True(ok)
}

func helperToPrepareTarball(workDir string) (string, error) {
	testFilePath, err := createTestFiles(workDir)
	if err != nil {
		return "", errors.Wrapf(err, "failed to create test files")
	}

	tarFilePath := path.Join(workDir, "dir.tar.gz")

	dist, err := os.Create(tarFilePath)
	if err != nil {
		return "", errors.Wrapf(err, "failed to create tarball file %s", tarFilePath)
	}
	defer func() { _ = dist.Close() }()

	gz := gzip.NewWriter(dist)
	defer func() { _ = gz.Close() }()

	tw := tar.NewWriter(gz)
	defer func() { _ = tw.Close() }()

	walkErr := filepath.Walk(testFilePath, func(path string, info fs.FileInfo, err error) error {
		if err != nil {
			return errors.Wrapf(err, "failed to access path %s", path)
		}

		relativePath, ok := strings.CutPrefix(path, workDir)
		if !ok {
			return errors.Newf("failed to get relative path for %s", path)
		}

		relativePath = strings.TrimPrefix(relativePath, "/")
		if relativePath == "" {
			return nil
		}

		if info.IsDir() {
			if err := tw.WriteHeader(&tar.Header{
				Name:     relativePath + "/",
				Mode:     int64(info.Mode()),
				ModTime:  info.ModTime(),
				Typeflag: tar.TypeDir,
			}); err != nil {
				return errors.Wrapf(err, "failed to write header for directory %s", path)
			}
			return nil
		}

		if err := tw.WriteHeader(&tar.Header{
			Name:    relativePath,
			Mode:    int64(info.Mode()),
			ModTime: info.ModTime(),
			Size:    info.Size(),
		}); err != nil {
			return errors.Wrapf(err, "failed to write header to %s", path)
		}

		f, err := os.Open(path)
		if err != nil {
			return errors.Wrapf(err, "failed to open %s", path)
		}
		defer func() { _ = f.Close() }()

		if _, err := io.Copy(tw, f); err != nil {
			return errors.Wrapf(err, "failed to copy content to %s", path)
		}

		return nil
	})
	if walkErr != nil {
		return "", errors.Wrapf(walkErr, "failed to walk through directory %s", workDir)
	}

	return tarFilePath, nil
}

func TestHelperToPrepareTarball(t *testing.T) {
	is := assert.New(t)

	workDir := t.TempDir()
	tarFilePath, err := helperToPrepareTarball(workDir)
	is.NoError(err)

	_, err = os.Stat(tarFilePath)
	is.NoError(err)
}
