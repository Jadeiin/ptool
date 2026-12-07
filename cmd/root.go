package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	log "github.com/sirupsen/logrus"
	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/cli/brushcmd"
	"github.com/sagan/ptool/internal/cli/clientcmd"
	"github.com/sagan/ptool/internal/cli/configcmd"
	"github.com/sagan/ptool/internal/cli/sitecmd"
	"github.com/sagan/ptool/internal/cli/statuscmd"
	"github.com/sagan/ptool/internal/cli/suggest"
	"github.com/sagan/ptool/internal/cli/torrentcmd"
	"github.com/sagan/ptool/internal/cli/versioncmd"
	"github.com/sagan/ptool/internal/cli/xseedcmd"
	"github.com/sagan/ptool/internal/config"
	"github.com/sagan/ptool/internal/constants"
	"github.com/sagan/ptool/internal/site/transport"
	"github.com/sagan/ptool/internal/util/osutil"
)

type rootOptions struct {
	configPath string
	timezone   string
	lockFile   string
	fork       bool
	globalLock bool
	lockOrExit bool
	verbosity  int
	network    transport.Options
}

type commandLine struct {
	session     *app.Session
	root        *cobra.Command
	options     rootOptions
	suggestions *suggest.Suggestions
	history     *ShellHistoryStruct
	started     bool
	inAlias     bool
	args        []string
	exitShell   bool
	forceExit   bool
}

// NewRoot creates a fresh Cobra command tree backed by session.
func NewRoot(session *app.Session) *cobra.Command {
	return newCommandLine(session).root
}

func newCommandLine(session *app.Session) *commandLine {
	r := &commandLine{session: session, suggestions: suggest.New(session.Config, session.Clients)}
	r.root = &cobra.Command{
		Use:   "ptool",
		Short: "ptool is a command-line program which facilitates the use of private tracker sites and BitTorrent clients.",
		Long: `ptool is a command-line program which facilitates the use of private tracker sites and BitTorrent clients.
It's a free and open-source software released under the AGPL-3.0 license,
visit https://github.com/sagan/ptool for source codes and other infomation.`,
		SilenceErrors:      true,
		SilenceUsage:       true,
		DisableSuggestions: true,
		PersistentPreRunE:  r.prepare,
	}
	r.bindFlags()
	r.root.AddCommand(r.newAliasCommand(), r.newRunCommand(), r.newShellCommand())
	r.root.AddCommand(clientcmd.Commands(session, r.suggestions)...)
	r.root.AddCommand(sitecmd.Commands(session, r.suggestions, func() { r.exitShell = true })...)
	r.root.AddCommand(torrentcmd.Commands(session, r.suggestions)...)
	r.root.AddCommand(brushcmd.Commands(session, r.suggestions)...)
	r.root.AddCommand(xseedcmd.Commands(session, r.suggestions)...)
	r.root.AddCommand(configcmd.Commands(session)...)
	r.root.AddCommand(statuscmd.NewCommand(session, r.suggestions), versioncmd.NewCommand(session))
	return r
}

func Execute(args []string) int {
	r := newCommandLine(app.NewSession(""))
	err := r.dispatch(args, true)
	if !r.forceExit {
		r.close()
	}
	if err != nil {
		if !r.session.InShell || !r.exitShell {
			fmt.Fprintf(r.root.OutOrStdout(), "Error: %v.\n", err)
		}
		return 1
	}
	return 0
}

func (r *commandLine) dispatch(args []string, allowAlias bool) error {
	previous := r.args
	r.args = args
	r.root.SetArgs(args)
	defer func() {
		r.args = previous
		r.root.SetArgs(previous)
	}()
	err := r.root.Execute()
	if err != nil && allowAlias && strings.HasPrefix(err.Error(), "unknown command ") {
		log.Debugf("Unknown command. Try to parse input as alias: %v", args)
		return r.dispatch(append([]string{"alias"}, args...), false)
	}
	return err
}

func (r *commandLine) prepare(command *cobra.Command, _ []string) error {
	if !r.started {
		if err := r.start(); err != nil {
			return err
		}
		r.started = true
	}
	r.session.SetNetwork(r.options.network)
	if readsConfig(command) {
		if err := r.session.Config.Load(); err != nil {
			return err
		}
	}
	if r.session.InShell && r.session.Config.Get().ShellMaxHistory > 0 && len(r.args) != 0 &&
		r.args[0] != "exit" && r.args[0] != "exitf" {
		r.history.Write(strings.Join(r.args, " "))
	}
	return nil
}

func readsConfig(command *cobra.Command) bool {
	switch command.CommandPath() {
	case "ptool clientctl":
		return false // Client lookup loads configuration when needed.
	case "ptool version", "ptool run", "ptool config", "ptool config create", "ptool config example", "ptool sites", "ptool sites show":
		return false
	case "ptool maketorrent", "ptool parsetorrent", "ptool edittorrent", "ptool verifytorrent",
		"ptool hardlink cp", "ptool hardlink torrent":
		return false // Torrent sources load configuration when resolving a remote locator.
	}
	switch command.Name() {
	case "help", "completion", "bash", "zsh", "fish", "powershell", "__complete", "__completeNoDesc":
		return false
	}
	return true
}

func (r *commandLine) start() error {
	opts := r.options
	if opts.fork {
		osutil.Fork("--fork")
	}
	if opts.timezone != "" {
		location, err := time.LoadLocation(opts.timezone)
		if err != nil {
			return fmt.Errorf("invalid --timezone flag: %w", err)
		}
		time.Local = location
		os.Setenv("TZ", opts.timezone)
	}
	if err := r.session.Config.SetPath(opts.configPath); err != nil {
		return err
	}
	log.SetLevel(log.Level(3 + opts.verbosity))
	isTTY := term.IsTerminal(int(os.Stdin.Fd()))
	width, height, _ := term.GetSize(int(os.Stdout.Fd()))
	log.Debugf("ptool start: %v", os.Args)
	log.Debugf("tty=%t, width=%d, height=%d", isTTY, width, height)
	log.Infof("config file: %s", r.session.Config.Path())
	if err := r.session.Lock(opts.lockFile, opts.globalLock, opts.lockOrExit); err != nil {
		return err
	}
	if opts.lockFile != "" || opts.globalLock {
		log.Infof("Lock acquired")
	}
	r.history = &ShellHistoryStruct{filename: filepath.Join(r.session.Config.Dir(), config.HISTORY_FILENAME)}
	return nil
}

func (r *commandLine) close() {
	if r.session.InShell && r.history != nil {
		if limit := r.session.Config.Get().ShellMaxHistory; limit > 0 {
			r.history.Truncate(int(limit))
		}
		r.history.reset()
	}
	if err := r.session.Close(); err != nil {
		log.Warnf("Failed to close session: %v", err)
	}
}

func (r *commandLine) bindFlags() {
	// global flags
	r.root.PersistentFlags().BoolVarP(&r.options.network.Diagnostics.DumpHeaders, "dump-headers", "", false,
		`Dump HTTP headers to log (error level) - may contain sensitive info`)
	r.root.PersistentFlags().BoolVarP(&r.options.network.Diagnostics.DumpBodies, "dump-bodies", "", false,
		`Dump HTTP headers and bodies to log (error level) - may contain sensitive info`)
	r.root.PersistentFlags().BoolVarP(&r.options.network.Insecure, "insecure", "", false,
		`Temporarily disable all TLS / https cert verifications during this session. `+
			`To permanently disable TLS cert verifications, `+
			`add "siteInsecure = true" line to the top of ptool.toml config file`)
	r.root.PersistentFlags().BoolVarP(&r.options.fork, "fork", "", false,
		"Enables a daemon mode that runs the ptool process in the background (detached from current terminal). "+
			"The current stdout / stderr will still be used so you may want to redirect them to files using pipe. "+
			"It only works on Linux platform")
	r.root.PersistentFlags().BoolVarP(&r.options.lockOrExit, "lock-or-exit", "", false,
		`Used with "--lock". If failed to acquire lock, exit 1 immediately instead of waiting`)
	r.root.PersistentFlags().BoolVarP(&r.options.globalLock, "global-lock", "", false,
		"Similar to --lock but does NOT require a filename. "+
			"All ptool instances which use the same config dir share the lock")
	r.root.PersistentFlags().Int64VarP(&r.options.network.Timeout, "timeout", "", 0,
		`Temporarily set the http / network request timeout during this session (seconds). `+
			`To set timeout permanently, add "siteTimeout = 5" line to the top of ptool.toml config file. `+
			`-1 == infinite`)
	r.root.PersistentFlags().StringVarP(&r.options.configPath, "config", "", r.session.Config.Path(),
		"Config file ([ptool.toml])")
	r.root.PersistentFlags().StringVarP(&r.options.lockFile, "lock", "", "",
		"Lock filename. If set, ptool will acquire the lock on the file before executing command. "+
			"It is intended to be used to prevent multiple invocations of ptool process at the same time. "+
			"If the lock file does not exist, it will be created automatically. "+
			"However, it will NOT be deleted after ptool process exits")
	r.root.PersistentFlags().StringVarP(&r.options.network.Proxy, "proxy", "", "",
		`Temporarily set the network proxy used during this session. `+
			`It has the highest priority and will override all other proxy settings in config file or env. `+
			`E.g. "http://127.0.0.1:1080", "socks5://127.0.0.1:7890". To disable proxy, set it to "`+constants.NONE+`"`)
	r.root.PersistentFlags().StringVarP(&r.options.timezone, "timezone", "", "",
		`Force set the timezone used by the program during this session. It will overwrite the system timezone. `+
			`E.g. "UTC", "Asia/Shanghai"`)
	r.root.PersistentFlags().CountVarP(&r.options.verbosity, "verbose", "v", `verbose (-v, -vv, -vvv). `+
		`Print lots more stuff (repeat for more). `+
		`Log level: Default=warn(3), "-v"=info(4), "-vv"=debug(5), "-vvv"=trace(6)`)
}
