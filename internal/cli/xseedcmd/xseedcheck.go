package xseedcmd

import (
	"fmt"
	"os"

	"github.com/influxdata/go-prompt"
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/cli"
	"github.com/sagan/ptool/internal/cli/suggest"
	"github.com/sagan/ptool/internal/xseed"
)

type xseedcheckOptions struct {
	session     *app.Session
	defaultSite string
	forceLocal  bool
	showAll     bool
}

func newXseedcheckCommand(session *app.Session, completions *suggest.Suggestions) *cobra.Command {
	c := &xseedcheckOptions{
		session: session,
	}
	command := &cobra.Command{
		Use:   "xseedcheck {client} {infoHash} {torrentFilename | torrentId | torrentUrl}",
		Short: "Check whether a torrent in client is identical with a torrent file.",
		Long: `Check whether a torrent in client is identical with a torrent file.
{torrentFilename | torrentId | torrentUrl}: could be a local filename (e.g. "*.torrent" or "[M-TEAM]CLANNAD.torrent"),
site torrent id (e.g. "mteam.488424") or url (e.g. "https://kp.m-team.cc/details.php?id=488424").
Torrent url that does NOT belong to any site (e.g. a public site url) is also supported.
Use a single "-" to read .torrent file contents from stdin.

Only filename and size will be compared. Not the disk file contents themselves.`,
		Args: cobra.MatchAll(cobra.ExactArgs(3), cobra.OnlyValidArgs),
		RunE: c.xseedcheck,
	}
	completions.Add(command, func(document *prompt.Document) []prompt.Suggest {
		info := suggest.Parse(document)
		if info.LastArgIndex < 1 {
			return nil
		}
		if info.LastArgIsFlag {
			return nil
		}
		switch info.LastArgIndex {
		case 1:
			return completions.ClientArg(info.MatchingPrefix)
		case 2:
			return completions.InfoHashArg(info.MatchingPrefix, info.Args[1])
		case 3:
			return suggest.FileArg(info.MatchingPrefix, ".torrent", false)
		default:
			return nil
		}
	})
	command.Flags().BoolVarP(&c.showAll, "all", "a", false, "show full comparison result")
	command.Flags().BoolVarP(&c.forceLocal, "force-local", "", false, "Force treat the arg as local torrent filename")
	command.Flags().StringVarP(&c.defaultSite, "site", "", "", "Set default site of torrent url")
	return command
}

func (c *xseedcheckOptions) xseedcheck(cmd *cobra.Command, args []string) error {
	clientName := args[0]
	infoHash := args[1]
	torrent := args[2]
	clientInstance, err := c.session.Clients.CreateClient(clientName)
	if err != nil {
		return fmt.Errorf("failed to create client: %w", err)
	}
	_, tinfo, _, _, _, _, _, err := c.session.Torrents.GetTorrentContent(c.session.InShell, torrent, c.defaultSite, c.forceLocal, false, nil, false, nil)
	if err != nil {
		return fmt.Errorf("failed to get %s: %w", torrent, err)
	}
	if tinfo.InfoHash == infoHash {
		fmt.Printf("Result: identical. Torrent %s has the same infoHash with client %s torrent.\n", torrent, clientName)
		return nil
	}
	clientTorrentContents, err := clientInstance.GetTorrentContents(infoHash)
	if err != nil {
		return fmt.Errorf("failed to get client torrent contents info: %w", err)
	}
	compareResult := xseed.CheckFiles(tinfo, clientTorrentContents)
	if compareResult == 0 {
		fmt.Printf("Result: ✓. Torrent %s has the same contents with client %s torrent.\n", torrent, clientName)
	} else if compareResult == 1 {
		fmt.Printf("Result: ✓*. Torrent %s has the same (partial) contents with client %s torrent.\n", torrent, clientName)
	} else if compareResult == -2 {
		fmt.Printf("Result: X*. Torrent %s has the DIFFERENT root folder, but same contents with client %s torrent.\n",
			torrent, clientName)
	} else {
		fmt.Printf("Result: X. Torrent %s does NOT has the same contents with client %s torrent.\n", torrent, clientName)
	}
	if c.showAll {
		fmt.Printf("\n")
		fmt.Printf("Client: %s torrent\n", infoHash)
		for i, clientTorrentFile := range clientTorrentContents {
			fmt.Printf("%-5d  %-15d  %s\n", i+1, clientTorrentFile.Size, clientTorrentFile.Path)
		}

		fmt.Printf("\n")
		fmt.Printf("Torrent file: %s\n", torrent)
		cli.PrintTorrentFiles(os.Stdout, tinfo, true, true)
	}
	if compareResult < 0 {
		return fmt.Errorf("not match")
	}
	return nil
}
