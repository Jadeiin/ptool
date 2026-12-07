package configcmd

import (
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/config"
)

type configcmdExampleOptions struct {
	session *app.Session
	format  string
}

func newConfigcmdExampleCommand(session *app.Session) *cobra.Command {
	c := &configcmdExampleOptions{
		session: session,
	}
	command := &cobra.Command{
		Use:   "example",
		Short: "Display example config file contents.",
		Long:  `Display example config file contents.`,
		Args:  cobra.MatchAll(cobra.ExactArgs(0), cobra.OnlyValidArgs),
		RunE:  c.example,
	}
	command.Flags().StringVarP(&c.format, "format", "", "", `Select the format of example config file to display, `+
		`e.g. "toml", "yaml". By default it uses the format of current config file`)
	return command
}

func (c *configcmdExampleOptions) example(cmd *cobra.Command, args []string) error {
	if c.format == "" {
		c.format = c.session.Config.Type()
	}
	if file, err := config.DefaultConfigFs.Open(config.EXAMPLE_CONFIG_FILE + "." + c.format); err != nil {
		return fmt.Errorf("unsupported config file type %q: %w", c.format, err)
	} else {
		fmt.Printf("# %s.%s\n\n", config.EXAMPLE_CONFIG_FILE, c.format)
		io.Copy(os.Stdout, file)
		return nil
	}
}
