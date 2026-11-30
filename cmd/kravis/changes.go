package main

import (
	"github.com/spf13/cobra"

	"github.com/diegomarino/kravis/internal/domain"
)

func (a *app) changesCommand() *cobra.Command {
	var o domain.ChangesOptions
	var allHolders bool
	cmd := &cobra.Command{
		Use:   "changes",
		Short: "List the records of every type updated since an instant, oldest update first",
		Long: "One row per record updated at or after --since, with its type, ID, version, updated_at, updated_by and title or name, " +
			"as the record is now, live or not: it is not a history of events, and updated_by is only the last author. " +
			"--since takes an RFC 3339 time (without its offset, in the workspace timezone), a date (its midnight in the workspace timezone) " +
			"or a duration back from now in hours or days (12h, 7d). An actor limits the work records to its holder unless --all-holders.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return a.readLimited(cmd, allHolders, func(ws *domain.Workspace, holder string) (any, error) {
				o.Holder = holder
				return ws.Changes(o)
			})
		},
	}
	f := cmd.Flags()
	f.StringVar(&o.Since, "since", "", "the instant from which updates count: RFC 3339, a date, or 12h or 7d back from now")
	f.StringArrayVar(&o.By, "by", nil, "only records whose last change is by this user (repeatable)")
	f.StringArrayVar(&o.Types, "type", nil, "only this type: user, person, organization, interaction, task, deal, project or note (repeatable)")
	f.BoolVar(&allHolders, "all-holders", false, "do not limit the work records to the actor's holder")
	f.IntVar(&o.Page.Limit, "limit", domain.DefaultLimit, "the most records to return; 0 returns them all")
	f.StringVar(&o.Page.Cursor, "cursor", "", "continue from the next_cursor of the previous page")
	return cmd
}
