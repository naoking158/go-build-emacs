package builder_test

import (
	"io"
	"naoking158/go-build-emacs/builder"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path"
	"testing"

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
	server := httptest.NewServer(mux)
	defer server.Close()

	t.Run("valid url", func(t *testing.T) {
		fileURL, err := url.JoinPath(server.URL, "test")
		is.NoError(err)
		destPath, err := builder.DownloadFile(fileURL, workDir)
		is.NoError(err)

		filePath := path.Join(workDir, "test")
		is.Equal(filePath, destPath)

		content, err := os.ReadFile(destPath)
		is.NoError(err)
		is.Equal(fileContent, string(content))
	})

	t.Run("invalid: not found", func(t *testing.T) {
		fileURL, err := url.JoinPath(server.URL, "not-found")
		is.NoError(err)

		_, err = builder.DownloadFile(fileURL, workDir)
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

		fileURL, err := url.JoinPath(server.URL, fileName)
		is.NoError(err)

		destPath, err := builder.DownloadFile(fileURL, workDir)
		is.NoError(err)
		is.Equal(filePath, destPath)

		content, err := os.ReadFile(destPath)
		is.NoError(err)
		is.Equal(existFileContent, string(content))
	})
}

func TestBuilder_DownloadPatches(t *testing.T) {
	is := assert.New(t)

	rootDir := "/tmp"
	version := builder.V31
	cfg := builder.NewConfig(rootDir, version)
	builder := builder.NewBuilder(cfg)

	patchDir, err := builder.DownloadPatches()
	is.NoError(err)

	expected := path.Join(rootDir, string(version), "patches")
	is.Equal(expected, patchDir)
}
