package builder

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"time"

	"github.com/cockroachdb/errors"
)

type MajorVersion string

const (
	V31 MajorVersion = "31"
	V30 MajorVersion = "30"
	V29 MajorVersion = "29"
)

func (v MajorVersion) EmacsMirrorURL() string {
	versionName := fmt.Sprintf("emacs-%s", v)
	if v == V31 {
		versionName = "master"
	}

	return fmt.Sprintf("https://github.com/emacs-mirror/emacs/tarball/%s", versionName)
}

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

func (b Builder) DownloadEmacsTarball(ctx context.Context) (string, error) {
	tarballDir := path.Join(b.cfg.WorkDir(), "tarball")
	fileName := fmt.Sprintf("%s-%s.tar.gz", b.cfg.majorVersion, time.Now().Format("20060102"))
	tarballPath := path.Join(tarballDir, fileName)

	url := b.cfg.majorVersion.EmacsMirrorURL()
	_, err := DownloadFile(ctx, url, tarballPath)
	if err != nil {
		return "", errors.Wrapf(err, "failed to download emacs tarball from %s", url)
	}

	return tarballPath, nil
}

func (b Builder) DownloadPatches(ctx context.Context) (string, error) {
	patchDir := path.Join(b.cfg.WorkDir(), "patches")
	for _, url := range b.patchURLs {
		fileName := path.Base(url)
		filePath := path.Join(patchDir, fileName)
		_, _ = DownloadFile(ctx, url, filePath)
	}

	return patchDir, nil
}

func DownloadFile(ctx context.Context, fromURL string, filePath string) (string, error) {
	if _, err := os.Stat(filePath); !errors.Is(err, os.ErrNotExist) {
		return filePath, nil
	}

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

	if err := os.MkdirAll(path.Dir(filePath), os.ModePerm); err != nil {
		return "", errors.Wrapf(err, "failed to create directory %s", path.Dir(filePath))
	}

	out, err := os.Create(filePath)
	if err != nil {
		return "", errors.Wrapf(err, "failed to create file %s", filePath)
	}
	defer func() {
		_ = out.Close()
		if err != nil {
			_ = os.Remove(filePath)
		}
	}()

	if _, err := io.Copy(out, resp.Body); err != nil {
		return "", errors.Wrapf(err, "failed to write to file %s", filePath)
	}

	return filePath, nil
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
