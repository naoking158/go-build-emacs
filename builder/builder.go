package builder

import "path"

type Config struct {
	rootDir string
	version string
}

func NewConfig(rootDir string, version string) Config {
	return Config{
		rootDir: rootDir,
		version: version,
	}
}

func (c Config) WorkDir() string {
	return path.Join(c.rootDir, c.version)
}

type Builder struct {
	cfg Config
}

func NewBuilder(cfg Config) Builder {
	return Builder{
		cfg: cfg,
	}
}

func (b Builder) DownloadPatches() string {
	return path.Join(b.cfg.WorkDir(), "patches")
}

func (b Builder) Run() error {
	return nil
}
