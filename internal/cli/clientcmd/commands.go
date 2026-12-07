package clientcmd

import (
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/cli/suggest"
)

func Commands(session *app.Session, completions *suggest.Suggestions) []*cobra.Command {
	return []*cobra.Command{
		newAddCommand(session, completions),
		newAddtagsCommand(session, completions),
		newAddtrackersCommand(session, completions),
		newChecktagCommand(session, completions),
		newClientctlCommand(session, completions),
		newCreatecategoryCommand(session, completions),
		newCreatetagsCommand(session, completions),
		newDeleteCommand(session, completions),
		newDeletecategoriesCommand(session, completions),
		newDeletetagsCommand(session, completions),
		newEdittrackerCommand(session, completions),
		newExportCommand(session, completions),
		newFindaloneCommand(session, completions),
		newGetcategoriesCommand(session, completions),
		newGettagsCommand(session, completions),
		newMarkinvalidtrackerCommand(session, completions),
		newModifytorrentCommand(session, completions),
		newMovesavepathCommand(session, completions),
		newPartialdownloadCommand(session, completions),
		newPauseCommand(session, completions),
		newReannounceCommand(session, completions),
		newRecheckCommand(session, completions),
		newRemovetagsCommand(session, completions),
		newRemovetrackersCommand(session, completions),
		newRenametagCommand(session, completions),
		newResumeCommand(session, completions),
		newSetcategoryCommand(session, completions),
		newSetsavepathCommand(session, completions),
		newShowCommand(session, completions),
		newSkipcheckingCommand(session, completions),
		newTidyupCommand(session, completions),
		newTransfertorrentCommand(session, completions),
	}
}
