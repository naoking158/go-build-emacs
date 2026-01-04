package builder

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"

	"github.com/cockroachdb/errors"
)

type MajorVersion string

const (
	V31 MajorVersion = "31"
	V30 MajorVersion = "30"
	V29 MajorVersion = "29"
)

// TODO: fill in actual patch URLs
var majorVersionToPatchURLs = map[MajorVersion][]string{
	V31: {
		"https://github.com/d12frosted/homebrew-emacs-plus/raw/master/patches/emacs-30/round-undecorated-frame.patch",
		"https://github.com/d12frosted/homebrew-emacs-plus/raw/master/patches/emacs-30/system-appearance.patch",
	},
}

type Config struct {
	rootDir      string
	majorVersion MajorVersion
}

func NewConfig(rootDir string, version MajorVersion) Config {
	return Config{
		rootDir:      rootDir,
		majorVersion: version,
	}
}

func (c Config) WorkDir() string {
	return path.Join(c.rootDir, string(c.majorVersion))
}

type Builder struct {
	cfg       Config
	patchURLs []string
}

func NewBuilder(cfg Config) Builder {
	patchURLs, ok := majorVersionToPatchURLs[cfg.majorVersion]
	if !ok {
		panic("unsupported major version: " + string(cfg.majorVersion))
	}

	return Builder{
		cfg:       cfg,
		patchURLs: patchURLs,
	}
}

func (b Builder) Run(ctx context.Context) error {
	// download tarball
	// extract tarball
	// download patches
	// apply patches
	// autogen
	// configure
	// build
	return nil
}

func (b Builder) DownloadPatches(ctx context.Context) (string, error) {
	patchDir := path.Join(b.cfg.WorkDir(), "patches")
	for _, url := range b.patchURLs {
		_, _ = DownloadFile(ctx, url, patchDir)
	}

	return patchDir, nil
}

func DownloadFile(ctx context.Context, fromURL string, to string) (filePath string, err error) {
	fileName := path.Base(fromURL)
	destPath := path.Join(to, fileName)
	if err := os.MkdirAll(to, os.ModePerm); err != nil {
		return "", errors.Wrapf(err, "failed to create directory %s", to)
	}

	if _, err := os.Stat(destPath); !errors.Is(err, os.ErrNotExist) {
		return destPath, nil
	}

	out, err := os.Create(destPath)
	if err != nil {
		return "", errors.Wrapf(err, "failed to create file %s", to)
	}
	defer func() {
		_ = out.Close()
		if err != nil {
			_ = os.Remove(destPath)
		}
	}()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fromURL, nil)
	if err != nil {
		return "", errors.Wrapf(err, "failed to create request for %s", fromURL)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", errors.Wrapf(err, "failed to download patch from %s", fromURL)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return "", errors.Newf("failed to download file from %s: status code %d", fromURL, resp.StatusCode)
	}

	if _, err := io.Copy(out, resp.Body); err != nil {
		return "", errors.Wrapf(err, "failed to write to file %s", destPath)
	}

	return destPath, nil
}

func ExtractTarball(ctx context.Context, tarballPath string, to string) (string, error) {
	f, err := os.Open(tarballPath)
	if err != nil {
		return "", errors.Wrapf(err, "failed to open tarball %s", tarballPath)
	}
	defer func() { _ = f.Close() }()

	gzipReader, err := gzip.NewReader(f)
	if err != nil {
		return "", errors.Wrapf(err, "failed to create gzip reader for %s", tarballPath)
	}
	defer func() { _ = gzipReader.Close() }()

	tarReader := tar.NewReader(gzipReader)
	for {
		select {
		case <-ctx.Done():
			return "", errors.WithStack(ctx.Err())
		default:
		}

		header, err := tarReader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", errors.Wrapf(err, "failed to read tarball %s", tarballPath)
		}
		if header.Name == "" {
			continue
		}

		path := path.Join(to, header.Name)
		info := header.FileInfo()

		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(path, info.Mode()); err != nil {
				return "", errors.Wrapf(err, "failed to create directory %s", path)
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(path), info.Mode()|os.ModeDir|0o100); err != nil {
				return "", errors.Wrapf(err, "failed to create directory for file %s", path)
			}
			if err := func() error {
				out, err := os.Create(path)
				if err != nil {
					return errors.Wrapf(err, "failed to create file %s", path)
				}
				defer func() { _ = out.Close() }()

				if _, err := io.Copy(out, tarReader); err != nil {
					return errors.Wrapf(err, "failed to write to file %s", path)
				}
				return nil
			}(); err != nil {
				return "", errors.WithStack(err)
			}
		}
	}

	return to, nil
}
