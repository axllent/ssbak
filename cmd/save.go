package cmd

import (
	"errors"
	"fmt"
	"path"
	"path/filepath"

	"github.com/axllent/ssbak/internal/app"
	"github.com/axllent/ssbak/internal/sspak"
	"github.com/axllent/ssbak/internal/utils"
	"github.com/spf13/cobra"
)

// saveCmd represents the save command
var saveCmd = &cobra.Command{
	Use:   "save <webroot> <sspak>",
	Short: "Create .sspak backup of database and/or assets",
	Long:  `Create .sspak archive from a Silverstripe database and/or assets.`,
	Example: `  ssbak save ./ website.sspak
  ssbak save ./ website.sspak --assets-dir /path/to/shared/assets`,
	Args: cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := resolveOnlyFlags(cmd); err != nil {
			return err
		}

		if app.OnlyAssets {
			// the environment (.env) is only required for the database
			if !utils.IsDir(args[0]) {
				return fmt.Errorf("%s is not a directory", args[0])
			}
			root, err := filepath.Abs(args[0])
			if err != nil {
				return err
			}
			app.ProjectRoot = root
		} else if err := app.BootstrapEnv(args[0]); err != nil {
			return err
		}

		archive, err := sspak.New()
		if err != nil {
			return err
		}

		if !app.OnlyAssets {
			if err := archive.AddDatabase(); err != nil {
				return err
			}
		}

		if !app.OnlyDB {
			var (
				assetsDir string
				err       error
			)

			customAssetsDir, _ := cmd.Flags().GetString("assets-dir")

			if customAssetsDir != "" {
				// relative paths are relative to the webroot
				if !filepath.IsAbs(customAssetsDir) {
					customAssetsDir = filepath.Join(args[0], customAssetsDir)
				}
				if !utils.IsDir(customAssetsDir) {
					return fmt.Errorf("assets directory '%s' does not exist", customAssetsDir)
				}
				assetsDir = customAssetsDir
			} else if utils.IsDir(path.Join(app.ProjectRoot, "assets")) {
				assetsDir, err = app.RealPath(path.Join(app.ProjectRoot, "assets"))
				if err != nil {
					return err
				}
			} else if utils.IsDir(path.Join(app.ProjectRoot, "public", "assets")) {
				assetsDir, err = app.RealPath(path.Join(app.ProjectRoot, "public", "assets"))
				if err != nil {
					return err
				}
			} else {
				return errors.New("could not locate assets directory")
			}

			if err := archive.AddAssets(assetsDir); err != nil {
				return err
			}
		}

		return archive.Write(args[1])
	},
}

func init() {
	rootCmd.AddCommand(saveCmd)

	saveCmd.Flags().
		BoolVarP(&app.OnlyDB, "db", "", false, "only save the database, not the assets")

	saveCmd.Flags().
		BoolVarP(&app.OnlyAssets, "assets", "", false, "only save the assets, not the database")

	saveCmd.Flags().
		StringP("assets-dir", "", "", "save assets from this directory, relative to <webroot> unless absolute (default: public/assets)")

	saveCmd.Flags().
		BoolVarP(&app.IgnoreResampled, "ignore-resampled", "i", false, "ignore most resampled images")

	saveCmd.Flags().
		BoolVarP(&sspak.UseZSTD, "zstd", "z", false, "use zstd compression (experimental)")

	saveCmd.Flags().
		BoolVarP(&app.Verbose, "verbose", "v", false, "verbose output")
}
