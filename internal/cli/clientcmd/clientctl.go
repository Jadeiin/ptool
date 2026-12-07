package clientcmd

import (
	"fmt"
	"slices"
	"strings"

	"github.com/influxdata/go-prompt"
	log "github.com/sirupsen/logrus"
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/cli/suggest"
	"github.com/sagan/ptool/internal/util"
)

type clientctlOptions struct {
	session        *app.Session
	allOptions     []Option
	showParameters bool
	showRaw        bool
	showValuesOnly bool
}

func newClientctlCommand(session *app.Session, completions *suggest.Suggestions) *cobra.Command {
	c := &clientctlOptions{
		session: session,
		allOptions: []Option{
			{"global_download_speed_limit", 1, false, true, "Global download speed limit (/s)"},
			{"global_upload_speed_limit", 1, false, true, "Global upload speed limit (/s)"},
			{"global_download_speed", 1, true, false, "Current global download speed (/s)"},
			{"global_upload_speed", 1, true, false, "Current global upload speed (/s)"},
			{"free_disk_space", 2, true, false, "Current free disk space of default save path"},
			{"save_path", 0, false, false, "Default save path"},
			{"qb_*", 0, false, false, "The qBittorrent specific preferences. " +
				"For full list see https://github.com/qbittorrent/qBittorrent/wiki/" +
				"WebUI-API-(qBittorrent-4.1)#get-application-preferences . E.g. qb_start_paused_enabled"},
			{"tr_*", 0, false, false, "The transmission specific preferences. " +
				"For full list see https://github.com/transmission/transmission/blob/4.0.6/docs/rpc-spec.md#41-session-arguments . " +
				"Convert argument name to snake_case. E.g. tr_config_dir"},
		},
	}
	command := &cobra.Command{
		Use:   "clientctl {client} [{variable}[={value}] ...]",
		Short: "Get or set client config.",
		Long: `Get or set client config.
If '[={value}]' part is present, set the config, otherwise get current config.
{variable}: snake_case style config key. e.g. global_download_speed_limit
{value}: the value of config item to set. For config item of boolean type, use literal "false" or "true";
for config item of size or speed type, use unit chars (B/K/M/G/T/P/E), e.g. "10M" means 10MiB or 10MiB/s.

Examples:
  ptool clientctl local save_path # display current default download dir
  ptool clientctl local global_upload_speed_limit=10M # set global upload speed limit of local to 10MiB/s

For list of all supported variables, run 'ptool clientctl --parameters'`,
		RunE: c.clientctl,
	}
	command.Flags().BoolVarP(&c.showParameters, "parameters", "", false, "Print all parameters list and exit")
	command.Flags().BoolVarP(&c.showRaw, "raw", "", false, "Display config value data in raw format")
	command.Flags().BoolVarP(&c.showValuesOnly, "show-values-only", "", false, "Show config value data only")
	completions.Add(command, func(document *prompt.Document) []prompt.Suggest {
		info := suggest.Parse(document)
		if info.LastArgIndex < 1 {
			return nil
		}
		if info.LastArgIsFlag {
			return nil
		}
		if info.LastArgIndex == 1 {
			return completions.ClientArg(info.MatchingPrefix)
		}
		if strings.HasPrefix(info.MatchingPrefix, "=") {
			return nil
		}
		commpletions := [][2]string{}
		for _, option := range c.allOptions {
			commpletions = append(commpletions, [2]string{option.Name, option.Description})
		}
		return suggest.EnumArg(info.MatchingPrefix, commpletions)
	})
	return command
}

type Option struct {
	Name        string
	Type        int64 // 0 - normal; 1 - Speed; 2 - Size
	Readonly    bool
	Auto        bool
	Description string
}

func (c *clientctlOptions) clientctl(cmd *cobra.Command, args []string) error {
	if c.showParameters {
		out := cmd.OutOrStdout()
		fmt.Fprintf(out, "%-30s %-5s %-5s %s\n", "Name", "Type", "Auto", "Description")
		for _, option := range c.allOptions {
			permission := "rw"
			if option.Readonly {
				permission = "r"
			}
			auto := ""
			if option.Auto {
				auto = "✓"
			}
			fmt.Fprintf(out, "%-30s %-5s %-5s %s\n", option.Name, permission, auto, option.Description)
		}
		return nil
	}
	if len(args) < 1 {
		return fmt.Errorf("<client> not provided")
	}
	if c.showRaw && c.showValuesOnly {
		return fmt.Errorf("--raw and --show-values-only flags are NOT compatible")
	}
	clientName := args[0]
	clientInstance, err := c.session.Clients.CreateClient(clientName)
	if err != nil {
		return err
	}
	args = args[1:]
	errorCnt := int64(0)
	if len(args) == 0 {
		args = []string{}
		for _, option := range c.allOptions {
			if option.Auto {
				args = append(args, option.Name)
			}
		}
	}

	for _, variable := range args {
		s := strings.SplitN(variable, "=", 2)
		name := s[0]
		value := ""
		var err error
		if (clientInstance.GetClientConfig().Type == "qbittorrent" && strings.HasPrefix(variable, "qb_") ||
			clientInstance.GetClientConfig().Type == "transmission" && strings.HasPrefix(variable, "tr_")) &&
			len(variable) > 3 {
			if len(s) == 1 {
				value, err = clientInstance.GetConfig(name)
				if err != nil {
					log.Errorf("Error get %s: %v", name, err)
				}
			} else {
				value = s[1]
				err = clientInstance.SetConfig(name, value)
				if err != nil {
					log.Errorf("Error set %s: %v", name, err)
				}
			}
			if err == nil {
				if c.showValuesOnly {
					fmt.Printf("%v\n", value)
				} else {
					fmt.Printf("%s=%v\n", name, value)
				}
			} else {
				errorCnt++
			}
			continue
		}
		index := slices.IndexFunc(c.allOptions, func(o Option) bool { return o.Name == name })
		if index == -1 {
			return fmt.Errorf("Unrecognized parameter: %s", name)
		}
		option := c.allOptions[index]
		if len(s) == 1 {
			value, err = clientInstance.GetConfig(name)
			if err != nil {
				log.Errorf("Error get client %s config %s: %v", clientInstance.GetName(), name, err)
				errorCnt++
			}
		} else {
			if option.Readonly {
				log.Errorf("Error set client %s config %s: read-only", clientInstance.GetName(), name)
				errorCnt++
				continue
			}
			value = s[1]
			if option.Type > 0 {
				v, _ := util.RAMInBytes(value)
				err = clientInstance.SetConfig(name, fmt.Sprint(v))
			} else {
				err = clientInstance.SetConfig(name, value)
			}
			if err != nil {
				log.Errorf("Error set client %s config %s=%s: %v", clientInstance.GetName(), name, value, err)
				value = ""
				errorCnt++
			}
		}
		if c.showValuesOnly {
			fmt.Printf("%v\n", value)
		} else {
			printOption(name, value, option, c.showRaw)
		}
	}
	if errorCnt > 0 {
		return fmt.Errorf("%d errors", errorCnt)
	}
	return nil
}

func printOption(name string, value string, option Option, showRaw bool) {
	if value != "" && option.Type > 0 {
		ff, _ := util.RAMInBytes(value)
		if !showRaw {
			if option.Type == 1 {
				fmt.Printf("%s=%s/s\n", name, util.BytesSize(float64(ff)))
			} else {
				fmt.Printf("%s=%s\n", name, util.BytesSize(float64(ff)))
			}
		} else {
			fmt.Printf("%s=%d\n", name, ff)
		}
	} else {
		fmt.Printf("%s=%s\n", name, value)
	}
}
