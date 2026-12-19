package main

import (
	"github.com/spf13/cobra"

	"github.com/diegomarino/kravis/internal/domain"
)

func (a *app) dailyCommand() *cobra.Command {
	var o domain.DailyOptions
	var user string
	cmd := &cobra.Command{
		Use:   "daily",
		Short: "Report the day of one human or, with --team, of the holder: tasks, deals and changes",
		Long: "One response with the live tasks that are overdue, due today, due in the rest of this week (up to Sunday) and undated, each in one section; " +
			"the live deals, least recent activity first; and the records updated since --since, one row each (see kravis changes). " +
			"Dates are in the workspace timezone. It is the day of the actor, or of the handler when the actor is an agent, or of --user: the tasks they " +
			"are the assignee of and the deals they manage, live; its changes also cover their closed tasks and deals, and the projects, tasks, interactions and notes of those deals, by any author. " +
			"--team covers everything of the actor's holder. --tag and --any-tag look at each record's own and inherited tags; " +
			"with them the changes leave out users, which have none, and keep people and organizations only in the team's day.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ws, err := a.open()
			if err != nil {
				return err
			}
			act, err := a.actor(ws, false)
			if err != nil {
				return err
			}
			if act != nil {
				o.Actor = act.User
			}
			o.User = changed(cmd, "user", user)
			res, err := ws.Daily(o)
			if err != nil {
				return err
			}
			return a.emit(cmd, reply{Data: res, Filters: res.Filters})
		},
	}
	f := cmd.Flags()
	f.StringVar(&user, "user", "", "the day of this human of the actor's holder; not with --team")
	f.BoolVar(&o.Team, "team", false, "the day of the whole holder")
	f.StringVar(&o.Since, "since", "24h", "the instant from which changes count: RFC 3339, a date, or 12h or 7d back from now")
	f.IntVar(&o.DealsLimit, "deals-limit", domain.DefaultLimit, "the most deals to return; 0 returns them all")
	tagFilterFlags(f, &o.Tags)
	return cmd
}
