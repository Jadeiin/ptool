package cmd

import (
	"fmt"

	"github.com/google/shlex"
	"github.com/spf13/cobra"
)

func (r *commandLine) newRunCommand() *cobra.Command {
	return &cobra.Command{
		Use:                "run {cmdline}",
		Short:              `Run cmdline. Accept the whole cmdline as single arg, e.g. 'ptool run "status local -t"'.`,
		Long:               `Run cmdline. Accept the whole cmdline as single arg, e.g. 'ptool run "status local -t"'.`,
		DisableFlagParsing: true,
		Args:               cobra.MatchAll(cobra.ExactArgs(1), cobra.OnlyValidArgs),
		RunE:               r.runCommand,
	}
}

func (r *commandLine) runCommand(command *cobra.Command, args []string) error {
	cmdline := args[0]
	cmdlineArgs, err := shlex.Split(cmdline)
	if err != nil {
		return fmt.Errorf("failed to parse cmdline '%s': %w", cmdline, err)
	}
	fmt.Fprintf(command.ErrOrStderr(), "Run cmdline: %v\n", cmdlineArgs)
	return r.dispatch(cmdlineArgs, !r.session.InShell)
}
