package builder

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path"
	"path/filepath"
	"runtime"
	"strings"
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

	// TODO: check head commit hash
	return fmt.Sprintf("https://github.com/emacs-mirror/emacs/tarball/%s", versionName)
}

// TODO: fill in actual patch URLs
var majorVersionToPatchURLs = map[MajorVersion][]string{
	V31: {
		"https://github.com/d12frosted/homebrew-emacs-plus/raw/master/patches/emacs-31/round-undecorated-frame.patch",
		"https://github.com/d12frosted/homebrew-emacs-plus/raw/master/patches/emacs-31/system-appearance.patch",
	},
}

type OSVariant string

const (
	macOS OSVariant = "macos"
	linux OSVariant = "linux"
)

type Config struct {
	rootDir      string
	majorVersion MajorVersion
	osVariant    OSVariant
	nproc        uint
}

func NewConfig(rootDir string, version MajorVersion, nproc uint) (Config, error) {
	var osVariant OSVariant
	if runtime.GOOS == "darwin" {
		osVariant = macOS
	} else {
		osVariant = linux
	}

	expandedPath, err := expandHomedir(rootDir)
	if err != nil {
		return Config{}, errors.Wrapf(err, "failed to expand home directory in path %s", rootDir)
	}

	absRootDir, err := filepath.Abs(expandedPath)
	if err != nil {
		return Config{}, errors.Wrapf(err, "failed to get absolute path of %s", expandedPath)
	}

	return Config{
		rootDir:      absRootDir,
		majorVersion: version,
		osVariant:    osVariant,
		nproc:        nproc,
	}, nil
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
	fmt.Println("[1/7] Downloading Emacs tarball...")
	tarballPath, err := b.DownloadEmacsTarball(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to download emacs tarball")
	}

	fmt.Println("[2/7] Extracting tarball...")
	workDir := path.Join(b.cfg.WorkDir(), "source")
	sourceDir, err := ExtractTarball(ctx, tarballPath, workDir)
	if err != nil {
		return errors.Wrap(err, "failed to extract emacs tarball")
	}

	// TODO: decide whether to run make extraclean
	// if err := b.runMakeExtraClean(ctx, sourceDir); err != nil {
	// 	return errors.Wrap(err, "failed to run make extraclean")
	// }

	fmt.Println("[3/7] Downloading patches...")
	patchDir, err := b.DownloadPatches(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to download patches")
	}

	fmt.Println("[4/7] Applying patches...")
	if err := b.ApplyPatches(ctx, sourceDir, patchDir); err != nil {
		return errors.Wrap(err, "failed to apply patches")
	}

	fmt.Println("[5/7] Running autogen.sh...")
	if err := b.runAutogen(ctx, sourceDir); err != nil {
		return errors.Wrap(err, "failed to run autogen.sh")
	}

	fmt.Println("[6/7] Running configure...")
	if err := b.runConfigure(ctx, sourceDir); err != nil {
		return errors.Wrap(err, "failed to run configure")
	}

	fmt.Println("[7/7] Building Emacs (this may take a while)...")
	if err := b.runMakeBootstrap(ctx, sourceDir); err != nil {
		return errors.Wrap(err, "failed to run make bootstrap")
	}

	fmt.Println("Installing...")
	if err := b.runMakeInstall(ctx, sourceDir); err != nil {
		return errors.Wrap(err, "failed to run make install")
	}

	b.printInstallInstructions(sourceDir)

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

func (b Builder) ApplyPatches(ctx context.Context, sourceDir, patchDir string) error {
	entries, err := os.ReadDir(patchDir)
	if err != nil {
		return errors.Wrapf(err, "failed to read patch directory %s", patchDir)
	}

	for _, entry := range entries {
		if path.Ext(entry.Name()) != ".patch" {
			continue
		}

		patchPath := path.Join(patchDir, entry.Name())
		cmd := exec.CommandContext(ctx, "patch", "-p1", "-f", "-i", patchPath)
		cmd.Dir = sourceDir
		cmd.Stderr = os.Stderr
		cmd.Stdout = os.Stdout
		if err := cmd.Run(); err != nil {
			return errors.Wrapf(err, "failed to apply patch %s", patchPath)
		}
	}

	return nil
}

func (b Builder) runAutogen(ctx context.Context, sourceDir string) error {
	cmd := exec.CommandContext(ctx, "./autogen.sh")
	cmd.Dir = sourceDir
	cmd.Stderr = os.Stderr
	cmd.Stdout = os.Stdout
	if err := cmd.Run(); err != nil {
		return errors.Wrapf(err, "failed to run autogen.sh in %s", sourceDir)
	}
	return nil
}

func (b Builder) getConfigureArgs() []string {
	common := []string{
		"--with-native-compilation=aot",
		"--with-json",
		"--with-tree-sitter",
	}

	switch b.cfg.osVariant {
	case macOS:
		return append(common,
			"--with-ns",
			"--enable-mac-app=yes",
			"--disable-ns-self-contained",
			"--with-xml2",
			"--with-gnutls",
			"--with-imagemagick",
			"--with-xwidgets",
		)
	case linux: // TODO: differentiate between different Linux distros
		return append(common,
			"--with-x-toolkit=gtk3",
			"--with-xft",
			"--with-cairo",
			"--with-modules",
		)
	default:
		return common
	}
}

func (b Builder) runConfigure(ctx context.Context, sourceDir string) error {
	cmd := exec.CommandContext(ctx, "./configure", b.getConfigureArgs()...)
	cmd.Dir = sourceDir
	cmd.Stderr = os.Stderr
	cmd.Stdout = os.Stdout
	if err := cmd.Run(); err != nil {
		return errors.Wrapf(err, "failed to run configure in %s", sourceDir)
	}
	return nil
}

func (b Builder) makeCmd() string {
	makeCmd := "make"
	if b.cfg.osVariant == macOS {
		if _, err := exec.LookPath("gmake"); err == nil {
			makeCmd = "gmake"
		}
	}

	return makeCmd
}

//nolint:unused
func (b Builder) runMakeExtraClean(ctx context.Context, sourceDir string) error {
	cmd := exec.CommandContext(ctx, b.makeCmd(), "extraclean")
	cmd.Dir = sourceDir
	cmd.Stderr = os.Stderr
	cmd.Stdout = os.Stdout
	if err := cmd.Run(); err != nil {
		return errors.Wrapf(err, "failed to run make extraclean in %s", sourceDir)
	}
	return nil
}

func (b Builder) runMakeBootstrap(ctx context.Context, sourceDir string) error {
	cmd := exec.CommandContext(ctx, b.makeCmd(), fmt.Sprintf("--jobs=%v", b.cfg.nproc), "bootstrap")
	cmd.Dir = sourceDir
	cmd.Stderr = os.Stderr
	cmd.Stdout = os.Stdout
	if err := cmd.Run(); err != nil {
		return errors.Wrapf(err, "failed to run make bootstrap in %s", sourceDir)
	}
	return nil
}

func (b Builder) runMakeInstall(ctx context.Context, sourceDir string) error {
	cmd := exec.CommandContext(ctx, b.makeCmd(), "install")
	cmd.Dir = sourceDir
	cmd.Stderr = os.Stderr
	cmd.Stdout = os.Stdout
	if err := cmd.Run(); err != nil {
		return errors.Wrapf(err, "failed to run make install in %s", sourceDir)
	}
	return nil
}

func (b Builder) printInstallInstructions(sourceDir string) {
	fmt.Println("\n" + strings.Repeat("=", 60))
	fmt.Println("Build completed successfully!")
	fmt.Println(strings.Repeat("=", 60))

	if b.cfg.osVariant == macOS {
		appDir := path.Join(sourceDir, "nextstep", "Emacs.app")
		fmt.Println("\nTo create an Application symlink:")
		fmt.Printf("    ln -s %s /Applications/Emacs.app\n", appDir)
	}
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

// ExtractTarball extracts a tar.gz file to the specified directory.
// It returns the path to the root directory of the extracted contents.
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
	var rootDir string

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
			if rootDir == "" {
				rootDir = strings.TrimSuffix(header.Name, "/")
				if idx := strings.Index(rootDir, "/"); idx != -1 {
					rootDir = rootDir[:idx]
				}
			}
			if err := os.MkdirAll(path, info.Mode()); err != nil {
				return "", errors.Wrapf(err, "failed to create directory %s", path)
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(path), info.Mode()|os.ModeDir|0o100); err != nil {
				return "", errors.Wrapf(err, "failed to create directory for file %s", path)
			}
			if err := func() error {
				out, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode())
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

	return path.Join(to, rootDir), nil
}

func expandHomedir(path string) (string, error) {
	if path == "" || path[0] != '~' {
		return path, nil
	}

	usr, err := user.Current()
	if err != nil {
		return "", errors.WithStack(err)
	}
	return filepath.Join(usr.HomeDir, path[1:]), nil
}
