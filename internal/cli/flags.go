package cli

import (
	"errors"
	"fmt"
	"slices"

	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/constants"
)

// an enum of string type
type EnumFlag struct {
	DefaultOptionIndex int
	Description        string
	Options            [][2]string // array of [option, desc] pairs
}

type EnumValue struct {
	value       *string
	description string
	options     [][2]string
}

func (ev *EnumValue) String() string {
	return *ev.value
}

func (ev *EnumValue) Set(value string) error {
	if !slices.ContainsFunc(ev.options, func(option [2]string) bool {
		return option[0] == value
	}) {
		return errors.New("must be " + ev.tip())
	}
	*ev.value = value
	return nil
}

func (ev *EnumValue) Type() string {
	return "string"
}

func (ev *EnumValue) tip() string {
	str := "any of: "
	for i, option := range ev.options {
		if i > 0 {
			str += "|"
		}
		str += option[0]
	}
	return str
}

func (ev *EnumValue) cobraUsage() string {
	str := ev.description
	str += ". Any of: "
	for i, option := range ev.options {
		if i > 0 {
			str += " | "
		}
		str += option[0]
		if option[1] != "" {
			str += " (" + option[1] + ")"
		}
	}
	return str
}

func (ev *EnumValue) cobraCompletion() []string {
	completions := []string{}
	for _, option := range ev.options {
		completions = append(completions, fmt.Sprintf("%s\t%s", option[0], option[1]))
	}
	return completions
}

func AddEnumFlagP(command *cobra.Command, value *string, name string, shorthand string, flag *EnumFlag) {
	var vv = &EnumValue{
		value:       value,
		description: flag.Description,
		options:     flag.Options,
	}
	*vv.value = flag.Options[flag.DefaultOptionIndex][0]
	command.Flags().VarP(vv, name, shorthand, vv.cobraUsage())
	command.RegisterFlagCompletionFunc(name, func(cmd *cobra.Command, args []string, toComplete string) (
		[]string, cobra.ShellCompDirective) {
		return vv.cobraCompletion(), cobra.ShellCompDirectiveDefault
	})
}

// "name", "size", "speed", "state", "time", "tracker", "none"
var ClientTorrentSortFlag = &EnumFlag{
	Description: "Sort field of client torrents",
	Options: [][2]string{
		{"name", ""},
		{"size", ""},
		{"speed", ""},
		{"state", ""},
		{"time", ""},
		{"activity-time", ""},
		{"tracker", ""},
		{constants.NONE, ""},
	},
}

// size|time|name|seeders|leechers|snatched|none
var SiteTorrentSortFlag = &EnumFlag{
	Description: "Sort field of site torrents",
	Options: [][2]string{
		{"size", ""},
		{"time", ""},
		{"name", ""},
		{"seeders", ""},
		{"leechers", ""},
		{"snatched", ""},
		{constants.NONE, ""},
	},
}

// asc|desc
var OrderFlag = &EnumFlag{
	Description: "Sort order",
	Options: [][2]string{
		{"asc", ""},
		{"desc", ""},
	},
}

func YesNoAutoFlag(desc string) *EnumFlag {
	return &EnumFlag{
		Description: desc,
		Options: [][2]string{
			{"auto", ""},
			{"yes", ""},
			{"no", ""},
		},
	}
}

// pure flag: bool or counter flag. It does not have a value.
// all single-letter name (shorthand) flags are always considered as pure (for now),
// so they are not included in the list.
// non-pure flag: a flag which has a value. e.g. "--name=value", "--name value".
// This list is manually maintenanced for now.
var pureFlags = []string{
	"add-category-auto",
	"add-paused",
	"add-public-trackers",
	"add-respect-noadd",
	"all",
	"allow-filename-restricted-characters",
	"allow-long-name",
	"append",
	"backup",
	"bindable",
	"break",
	"check",
	"check-quick",
	"clients",
	"data-order",
	"dedupe",
	"delete-added",
	"delete-alone",
	"delete-fail",
	"dense",
	"dry-run",
	"force",
	"force-local",
	"fork",
	"free",
	"help",
	"include-downloaded",
	"insecure",
	"json",
	"largest",
	"latest",
	"lock-or-exit",
	"newest",
	"no-clean",
	"no-cover",
	"no-hr",
	"no-neutral",
	"no-paid",
	"parameters",
	"partial",
	"preserve",
	"preserve-if-xseed-exist",
	"private",
	"public",
	"raw",
	"remove-existing",
	"rename-added",
	"rename-fail",
	"rename-ok",
	"one-page",
	"original-order",
	"save-append",
	"sequential-download",
	"show-files",
	"show-id-only",
	"show-info-hash-only",
	"show-names-only",
	"show-trackers",
	"show-values-only",
	"sites",
	"skip-check",
	"skip-existing",
	"set-private",
	"set-public",
	"set-readonly",
	"slow",
	"strict",
	"sum",
	"use-comment-meta",
	"use-reflink",
	"verbose",
}

func IsPureFlag(name string) bool {
	return slices.Contains(pureFlags, name)
}
