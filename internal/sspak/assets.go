package sspak

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/axllent/ssbak/internal/app"
	"github.com/axllent/ssbak/internal/utils"
	"github.com/klauspost/compress/zstd"
)

// AddAssets adds the assets file to the File struct, given the path to the assets directory. It returns an error if the assets file could not be created.
func (f *File) AddAssets(assetsDir string) error {
	app.Log(fmt.Sprintf("Calculating size of '%s'", assetsDir))

	size, _ := utils.CalcSize(assetsDir)

	if err := utils.HasEnoughSpace(f.TempFolder, size); err != nil {
		return err
	}

	if UseZSTD {
		f.AssetsFile = filepath.Join(f.TempFolder, "assets.tar.zst")
	} else {
		f.AssetsFile = filepath.Join(f.TempFolder, "assets.tar.gz")
	}

	app.Log(fmt.Sprintf("Compressing '%s' (%s) to '%s'", assetsDir, utils.ByteToHr(size), f.AssetsFile))

	if app.IgnoreResampled {
		app.Log("Ignoring resampled images")
	}

	var err error
	assetsDir, err = filepath.Abs(assetsDir)
	if err != nil {
		return err
	}

	// create the assets archive
	files, err := os.ReadDir(assetsDir)
	if err != nil {
		return err
	}

	if len(files) == 0 {
		return errors.New("compress: input directory is empty")
	}

	file, err := os.Create(f.AssetsFile)
	if err != nil {
		return err
	}

	var (
		tarWriter  *tar.Writer
		zstdWriter *zstd.Encoder
		gzipWriter *gzip.Writer
	)

	if UseZSTD {
		zstdWriter, err = zstd.NewWriter(file)
		if err != nil {
			_ = file.Close()
			return err
		}
		tarWriter = tar.NewWriter(zstdWriter)
	} else {
		gzipWriter = gzip.NewWriter(file)
		tarWriter = tar.NewWriter(gzipWriter)
	}

	// the archive's top-level directory is always "assets", regardless of the source directory name
	err = tarAddDirectory(assetsDir, tarWriter, assetsArchiveRoot)
	if err != nil {
		tarWriter.Close()
		if zstdWriter != nil {
			zstdWriter.Close()
		}
		if gzipWriter != nil {
			gzipWriter.Close()
		}
		file.Close()
		return err
	}

	// Close tarWriter first to ensure all data is flushed to the underlying writer before closing it.
	if err = tarWriter.Close(); err != nil {
		if zstdWriter != nil {
			_ = zstdWriter.Close()
		}
		if gzipWriter != nil {
			_ = gzipWriter.Close()
		}
		file.Close()

		return err
	}

	if zstdWriter != nil {
		if err = zstdWriter.Close(); err != nil {
			file.Close()
			return err
		}
	}
	if gzipWriter != nil {
		if err = gzipWriter.Close(); err != nil {
			file.Close()
			return err
		}
	}

	return file.Close()
}

// LoadAssets extracts the assets archive from f.AssetsFile into assetsPath.
// The archive's top-level directory (normally "assets") is stripped, so the
// contents are extracted directly into assetsPath.
// Any existing assetsPath directory is renamed to <assetsPath>.old and deleted after a
// successful extraction. If the extraction fails, the original directory is restored.
// Callers should check the target with ValidateAssetsTarget first.
// It supports both tar.gz and tar.zst formats.
// When f.SourceSSPak is set the archive entry is streamed directly without temp files.
func (f *File) LoadAssets(assetsPath string) error {
	if assetsPath == "" {
		assetsPath = "assets"
	}
	assetsPath = filepath.Clean(assetsPath)
	oldPath := assetsPath + ".old"

	if f.SourceSSPak == "" {
		inSize, _ := utils.CalcSize(f.AssetsFile)
		if err := utils.HasEnoughSpace(existingParent(assetsPath), inSize); err != nil {
			return err
		}
	}

	// Open the archive before renaming anything, so a failure here leaves the
	// existing assets untouched.
	var extract func() error
	if f.SourceSSPak != "" {
		r, cleanup, err := openSSPakEntry(f.SourceSSPak, f.AssetsFile)
		if err != nil {
			return err
		}
		defer cleanup()

		extract = func() error {
			return extractAssetsFromReader(r, strings.HasSuffix(f.AssetsFile, ".tar.zst"), assetsPath)
		}
	} else {
		extract = func() error {
			return extractAssets(f.AssetsFile, assetsPath)
		}
	}

	renamed := false
	if IsDir(assetsPath) {
		if _, err := os.Lstat(oldPath); err == nil {
			return fmt.Errorf("'%s' already exists (possibly from a previous failed restore), please remove it first", oldPath)
		}

		app.Log(fmt.Sprintf("Renaming existing '%s' to '%s'", assetsPath, oldPath))
		if err := os.Rename(assetsPath, oldPath); err != nil {
			return err
		}
		renamed = true
	}

	app.Log(fmt.Sprintf("Unpacking '%s' to '%s'", f.AssetsFile, assetsPath))

	if app.IgnoreResampled {
		app.Log("Ignoring resampled images")
	}

	if err := extract(); err != nil {
		if renamed {
			// remove any partially extracted files & restore the original directory
			_ = os.RemoveAll(assetsPath)
			if rErr := os.Rename(oldPath, assetsPath); rErr != nil {
				return fmt.Errorf("%w (failed to restore original assets from '%s': %v)", err, oldPath, rErr)
			}
			app.Log(fmt.Sprintf("Restored original '%s'", assetsPath))
		}
		return err
	}

	// only schedule the original assets for deletion once extraction has succeeded
	if renamed {
		app.AddTempFile(oldPath)
	}

	outSize, _ := utils.CalcSize(assetsPath)
	app.Log(fmt.Sprintf("Restored '%s' (%s)", assetsPath, utils.ByteToHr(outSize)))

	return nil
}

// existingParent returns the closest existing directory of p (including p itself),
// used for disk space checks when the target directory does not exist yet.
func existingParent(p string) string {
	p, err := filepath.Abs(p)
	if err != nil {
		return "."
	}

	for !IsDir(p) {
		parent := filepath.Dir(p)
		if parent == p {
			break
		}
		p = parent
	}

	return p
}

// SkipResampled detects whether the assets is a resampled image
func skipResampled(filePath string) bool {
	if !app.IgnoreResampled {
		return false
	}

	for _, r := range app.ResampledRegex {
		// Silverstripe 5 generates thumbnails for CMS previews by default with `__FitMaxWzM1MiwyNjRd`
		if !strings.Contains(filePath, "__FitMaxWzM1MiwyNjRd.") && r.MatchString(filePath) {
			return true
		}
	}

	return false
}
