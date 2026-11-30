package main

import (
	"github.com/spf13/cobra"

	"github.com/diegomarino/kravis/internal/domain"
)

func (a *app) logCommand() *cobra.Command {
	var o domain.LogOptions
	var allHolders bool
	cmd := &cobra.Command{
		Use:   "log",
		Short: "List the change log: one event per write, oldest first",
		Long: "Every create, update and delete leaves one immutable event: when (at), who (actor), the operation (op), the record " +
			"(type, id, holder), its version before and after (0 after a delete) and the names of the fields that changed, never their values. " +
			"--since and --until take an RFC 3339 time (without its offset, in the workspace timezone), a date (its midnight in the workspace timezone) " +
			"or a duration back from now in hours or days (12h, 7d); with --since only the day folders from that day on are read, and --verbose logs them. " +
			"An actor sees the events of its own holder's records and of the people, organizations and users every holder shares, unless --all-holders.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return a.readLimited(cmd, allHolders, func(ws *domain.Workspace, holder string) (any, error) {
				o.Visible = holder
				o.Listed = func(prefix string) { a.log.Debug("list", "prefix", prefix) }
				return ws.Log(o)
			})
		},
	}
	f := cmd.Flags()
	f.StringVar(&o.Since, "since", "", "events at or after this instant: RFC 3339, a date, or 12h or 7d back from now")
	f.StringVar(&o.Until, "until", "", "events before this instant, in the same forms as --since")
	f.StringArrayVar(&o.By, "by", nil, "only events written by this user (repeatable)")
	f.StringArrayVar(&o.Types, "type", nil, "only this type: user, organization, person, interaction, task, deal, project or note (repeatable)")
	f.StringArrayVar(&o.IDs, "id", nil, "only the events of this record (repeatable)")
	f.StringVar(&o.Holder, "holder", "", "only the events of this holder's records")
	f.BoolVar(&allHolders, "all-holders", false, "do not limit the log to the actor's holder")
	f.IntVar(&o.Page.Limit, "limit", domain.DefaultLimit, "the most events to return; 0 returns them all")
	f.StringVar(&o.Page.Cursor, "cursor", "", "continue from the next_cursor of the previous page")
	cmd.AddCommand(a.logRepairCommand())
	return cmd
}

func (a *app) logRepairCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "repair <id>",
		Short: "Close the gaps that kravis check reports as EVENT_MISSING in one record's change log",
		Long: "Writes one event with op repair per gap of the record's chain, from the version the log knows to the one it lacks, " +
			"the last to the record's current version (0 once it is gone), and lists them; none when the chain has no gap. " +
			"A repair records that writes went unlogged; it does not say what they changed. " +
			"Run it when nobody else writes to the workspace: a record that changes while it reads fails with VERSION_CONFLICT, " +
			"but a write whose event is still on its way, or another repair, can still leave a duplicate step that check reports.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ws, err := a.open()
			if err != nil {
				return err
			}
			act, err := a.actor(ws, true)
			if err != nil {
				return err
			}
			evs, err := ws.RepairLog(act.User.ID, args[0])
			if err != nil {
				return err
			}
			return a.emit(cmd, reply{Data: evs, Warnings: a.globalBucket()})
		},
	}
}
