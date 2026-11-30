package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/diegomarino/kravis/internal/domain"
	"github.com/diegomarino/kravis/internal/storage"
	"github.com/diegomarino/kravis/internal/workspace"
)

func (a *app) initCommand() *cobra.Command {
	var in domain.InitInput
	cmd := &cobra.Command{
		Use:   "init",
		Short: "Create a workspace in the current folder, --workspace or KRAVIS_WORKSPACE",
		Long: "Create a workspace in the current folder, or in --workspace or KRAVIS_WORKSPACE: its configuration, the first own organization " +
			"and the first human user, who becomes the default actor on this machine, stored in $XDG_CONFIG_HOME/kravis/config.json (per machine, not in the workspace). " +
			"Rerunning it with the same data changes nothing.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			var missing []string
			for _, name := range []string{"timezone", "organization", "user"} {
				if !cmd.Flags().Changed(name) {
					missing = append(missing, "--"+name)
				}
			}
			if len(missing) > 0 {
				return domain.InvalidFlag(strings.TrimPrefix(missing[0], "--"), nil, "missing required flag(s): %s", strings.Join(missing, ", "))
			}
			root, err := os.Getwd()
			if given := a.given(); given != "" {
				root = given
			} else if err != nil {
				return err
			}
			a.log.Debug("initializing", "root", root)
			c, err := a.connect(root)
			if err != nil {
				return err
			}
			a.conn = c
			res, err := domain.Init(c, a.now, in)
			if err != nil {
				return err
			}
			// A matching rerun keeps an actor already stored; an interrupted
			// one finds none and gets it now.
			changed, err := workspace.SetDefaultActor(res.Workspace, res.UserID, res.Outcome == domain.OutcomeExisting)
			if err != nil {
				path, _ := workspace.ConfigPath()
				return &domain.Error{Code: domain.CodeStorageUnavailable, Cause: err,
					Message: fmt.Sprintf("the workspace exists at %s, but its default actor %s could not be saved: %v", root, res.UserID, err),
					Hint:    fmt.Sprintf("repair the local configuration file %s, then repeat init with the same arguments", path)}
			}
			a.log.Debug("default actor", "user", res.UserID, "stored", changed)
			return a.emit(cmd, reply{Data: res, Outcome: res.Outcome, Warnings: append(res.Warnings, a.globalBucket()...)})
		},
	}
	f := cmd.Flags()
	f.StringVar(&in.Timezone, "timezone", "", "IANA timezone of the workspace, such as Europe/Madrid")
	f.StringVar(&in.Organization, "organization", "", "name of the first own organization")
	f.StringVar(&in.UserKey, "user", "", "key of the first human user (its ID is us_<key>)")
	f.StringVar(&in.UserName, "user-name", "", "name of the first user")
	f.StringVar(&in.UserEmail, "user-email", "", "email of the person to link the first user to: found, or created with --user-name")
	return cmd
}

// workspaceData is the data of workspace.
type workspaceData struct {
	Workspace string `json:"workspace"`
	Connector string `json:"connector"`
	Location  string `json:"location"`
	Source    string `json:"source"`
	// Actor is null when no actor is declared.
	Actor *actorData `json:"actor"`
}

// actorData is the resolved actor, where it came from and its holder.
type actorData struct {
	ID     string `json:"id"`
	Source string `json:"source"`
	Holder string `json:"holder"`
}

func (a *app) workspaceCommand() *cobra.Command {
	var set string
	cmd := &cobra.Command{
		Use:   "workspace",
		Short: "Show the workspace in use and the actor",
		Long: "Show the workspace the commands run on: its ID, its connector (local or s3), its location (a folder or an s3:// URL) " +
			"and where it came from (flag for --workspace, environment for KRAVIS_WORKSPACE, search for the nearest folder with kravis.json). " +
			"It also shows the resolved actor (--actor, then KRAVIS_ACTOR, then the local configuration), where it came from and its holder, " +
			"or null when there is none. It needs no actor.\n" +
			"With --set-actor <user>, store a live user as this workspace's default actor in the local configuration, " +
			"$XDG_CONFIG_HOME/kravis/config.json (per machine, not in the workspace).",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ws, err := a.open()
			if err != nil {
				return err
			}
			out := workspaceData{Workspace: ws.Marker.Workspace, Connector: "local", Location: a.location, Source: a.source}
			if strings.HasPrefix(a.location, storage.S3Scheme) {
				out.Connector = "s3"
			}
			outcome := ""
			if cmd.Flags().Changed("set-actor") {
				user, err := ws.Actor(set)
				if err != nil {
					return err
				}
				changed, err := workspace.SetDefaultActor(ws.Marker.Workspace, user.ID, false)
				if err != nil {
					return err
				}
				outcome = "unchanged"
				if changed {
					outcome = domain.OutcomeUpdated
				}
			}
			// The actor that later commands will use: --actor or
			// KRAVIS_ACTOR still win over a default just stored.
			act, err := a.actor(ws, false)
			if err != nil {
				return err
			}
			if act != nil {
				out.Actor = &actorData{act.User.ID, act.Source, act.User.Holder}
			}
			return a.emit(cmd, reply{Data: out, Outcome: outcome})
		},
	}
	cmd.Flags().StringVar(&set, "set-actor", "", "store this live user as the default actor")
	return cmd
}

func (a *app) checkCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "check",
		Short: "Report what is wrong in the workspace",
		Long:  "Report what is wrong in the workspace as findings (code, record, message). It exits with code 6 when there are any, and never writes.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			root, err := a.find()
			if err != nil {
				return err
			}
			c, err := a.connect(root)
			if err != nil {
				return err
			}
			findings, err := domain.Check(c)
			if err != nil {
				return err
			}
			a.log.Debug("check", "root", root, "findings", len(findings))
			if len(findings) > 0 {
				a.exit = exitCheckFound
			}
			return a.emit(cmd, reply{Data: findings})
		},
	}
}
