package cmd

import (
	"fmt"

	"github.com/influxdata/go-prompt"
	"github.com/spf13/cobra"
)

func (r *commandLine) newShellCommand() *cobra.Command {
	commands, description := r.shellCommands()
	command := &cobra.Command{
		Use:   "shell",
		Short: "Start a interactive shell in which you can execute any ptool commands.",
		Long: `Start a interactive shell in which you can execute any ptool commands.

It supports auto-completion for all commands and their arguments.

Keyboard Shortcuts
TAB    		Trigger auto-completion
Ctrl + A	Go to the beginning of the line (Home)
Ctrl + E	Go to the end of the line (End)
Ctrl + P	Previous command (Up arrow)
Ctrl + N	Next command (Down arrow)
Ctrl + F	Forward one character
Ctrl + B	Backward one character
Ctrl + D	Delete character under the cursor
Ctrl + H	Delete character before the cursor (Backspace)
Ctrl + W	Cut the word before the cursor to the clipboard
Ctrl + K	Cut the line after the cursor to the clipboard
Ctrl + U	Cut the line before the cursor to the clipboard
Ctrl + L	Clear the screen`,
		Args: cobra.MatchAll(cobra.ExactArgs(0), cobra.OnlyValidArgs),
		RunE: func(_ *cobra.Command, _ []string) error {
			return r.runShell(commands, description)
		},
	}

	command.Long += fmt.Sprintf("\n\n%s\n\n%s", description, simpleHelp)
	return command
}

const simpleHelp = `Type "<command> -h" to see full help of any command
Note client data will be cached in shell, run "purge [client]..." to purge cache
Use "exit" or Ctrl + D (in new line) to exit shell
To disable suggestions panel, add "shellMaxSuggestions = 0" line to the top of ptool.toml config file`

func (r *commandLine) runShell(commands []*cobra.Command, description string) error {
	if r.session.InShell {
		return fmt.Errorf(`you cann't run "shell" command in shell itself`)
	}
	if r.options.fork || r.options.lockFile != "" || r.options.globalLock {
		return fmt.Errorf("--fork or --lock flag can NOT be used with shell")
	}
	// once in shell, one can only quit shell by exit the program.
	r.session.InShell = true
	silenceErrors := r.root.SilenceErrors
	r.root.SilenceErrors = false
	defer func() { r.root.SilenceErrors = silenceErrors }()
	options := []prompt.Option{
		prompt.OptionTitle("ptool-shell"),
		prompt.OptionPrefix("> "),
		prompt.OptionShowCompletionAtStart(),
		prompt.OptionSetExitCheckerOnInput(func(string, bool) bool { return r.exitShell }),
		prompt.OptionMaxSuggestion(uint16(r.session.Config.Get().ShellMaxSuggestions)),
	}
	history, err := r.history.Load()
	if err == nil {
		options = append(options, prompt.OptionHistory(history))
	}
	r.root.AddCommand(commands...)
	if !r.session.Config.Get().Hushshell {
		fmt.Printf("Welcome to ptool shell\n")
		fmt.Printf("%s\n", description)
		fmt.Printf("%s\n", simpleHelp)
		fmt.Printf(`For full help of ptool shell, type "shell -h"` + "\n")
		fmt.Printf(`To mute this message, add "hushshell = true" line to the top of ptool.toml config file` + "\n")
	}
	r.root.InitDefaultHelpCmd()
	r.root.CompletionOptions.DisableDefaultCmd = true
	r.root.PersistentFlags().Bool(persistFlagValuesFlag, false, "Persist last given value for flags")
	var shutdownErr error
	prompt.New(func(line string) {
		// Cobra prints execution errors because SilenceErrors is false in the shell.
		err := r.executeShellLine(line)
		if r.exitShell {
			shutdownErr = err
		}
	}, func(document prompt.Document) []prompt.Suggest {
		return r.shellSuggestions(&document)
	}, options...).Run()
	return shutdownErr
}
