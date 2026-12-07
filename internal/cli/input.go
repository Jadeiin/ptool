package cli

import (
	"fmt"
	"io"
	"os"
	"slices"

	"github.com/google/shlex"
	"golang.org/x/term"

	"github.com/sagan/ptool/internal/constants"
	"github.com/sagan/ptool/internal/util"
)

// Read whitespace splitted tokens from stdin
func ReadArgsFromStdin(inShell bool) ([]string, error) {
	if inShell {
		return nil, fmt.Errorf(`can NOT read args from stdin in shell mode`)
	} else if stdin, err := io.ReadAll(os.Stdin); err != nil {
		return nil, fmt.Errorf("failed to read stdin: %w", err)
	} else if data, err := shlex.Split(string(stdin)); err != nil {
		return nil, fmt.Errorf("failed to parse stdin to tokens: %w", err)
	} else {
		return data, nil
	}
}

// Ask user to confirm an (dangerous) action via typing yes in tty
func AskYesNoConfirm(prompt string) bool {
	if prompt == "" {
		prompt = "Will do the action"
	}
	fmt.Fprintf(os.Stderr, "%s, are you sure? (yes/no): ", prompt)
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		fmt.Fprintf(os.Stderr, `Abort due to stdin is NOT tty. Use a proper flag (like "--force") to skip the prompt`+"\n")
		return false
	}
	for {
		input := ""
		fmt.Scanf("%s\n", &input)
		switch input {
		case "yes", "YES", "Yes":
			return true
		case "n", "N", "no", "NO", "No":
			return false
		default:
			if len(input) > 0 {
				fmt.Fprintf(os.Stderr, "Respond with yes or no (Or use Ctrl+C to abort): ")
			} else {
				return false
			}
		}
	}
}

// Parse torrent list from args. If args is a single "-", read the list from stdin instead,
// unless stdin contents is a valid .torrent file, in which case returned torrents is ["-"]
// and stdin contents returned as stdinTorrentContents.
// It returns an error if parsed torrents list is empty.
func ParseTorrentsFromArgs(inShell bool, args []string) (torrents []string, stdinTorrentContents []byte, err error) {
	stdinTorrentContents = []byte{}
	torrents = util.ParseFilenameArgs(args...)
	if len(torrents) == 1 && torrents[0] == "-" {
		if inShell {
			err = fmt.Errorf(`"-" arg can not be used in shell`)
		} else if stdin, _err := io.ReadAll(os.Stdin); _err != nil {
			err = fmt.Errorf("failed to read stdin: %w", _err)
		} else if util.BytesHasAnyStringPrefix(stdin, constants.TorrentFileMagicNumbers...) {
			stdinTorrentContents = stdin
		} else if data, _err := shlex.Split(string(stdin)); _err != nil {
			err = fmt.Errorf("failed to parse stdin to tokens: %w", _err)
		} else {
			torrents = data
		}
	} else if slices.Contains(torrents, "-") {
		err = fmt.Errorf(`"-" arg can NOT be mixed up with others`)
	}
	if err == nil {
		torrents = util.UniqueSlice(torrents)
		if len(torrents) == 0 {
			err = fmt.Errorf("no torrent is provided")
		}
	}
	return
}

// Parse info-hash list from args. If args is a single "-", read the list from stdin instead.
// It returns an error if parsed info-hash list is empty.
func ParseInfoHashesFromArgs(inShell bool, args []string) (infoHashes []string, err error) {
	infoHashes = args
	if len(infoHashes) == 1 && infoHashes[0] == "-" {
		if data, _err := ReadArgsFromStdin(inShell); _err != nil {
			err = fmt.Errorf("failed to parse stdin to info hashes: %w", _err)
		} else {
			infoHashes = data
		}
	} else if slices.Contains(infoHashes, "-") {
		err = fmt.Errorf(`"-" arg can NOT be mixed up with others`)
	}
	if err == nil {
		infoHashes = util.UniqueSlice(infoHashes)
		if len(infoHashes) == 0 {
			err = fmt.Errorf("no info-hash is provided")
		}
	}
	return
}
