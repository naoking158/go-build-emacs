package builder_test

import (
	"naoking158/go-build-emacs/builder"
	"path"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestBuilder_DownloadFile(t *testing.T) {
	rootDir := "/tmp"
	version := "30"
	cfg := builder.NewConfig(rootDir, version)
	builder := builder.NewBuilder(cfg)

	patchDir := builder.DownloadPatches()

	is := assert.New(t)
	expected := path.Join(rootDir, version, "patches")
	is.Equal(expected, patchDir)
}
