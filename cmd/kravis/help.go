package main

import (
	"strings"

	"github.com/spf13/cobra"
)

// commandHelp is the long help and the examples of every command, by its
// path. --help prints them, and the CLI reference is generated from them
// with every example run (TestReference), so this is the one place to
// write them. Examples use the reference's workspace: Pam's Dunder Mifflin,
// with Laura Mendez of Bluefield Foods. A comment that starts with
// "Refused" marks an example that must fail.
var commandHelp = map[string]struct{ long, example string }{
	// Workspace.
	"init": {example: `  kravis init \
    --timezone America/New_York \
    --organization "Dunder Mifflin" \
    --user pam \
    --user-name "Pam Beesly"`},
	"workspace": {example: "  kravis workspace"},
	"check":     {example: "  kravis check"},
	"schema":    {example: "  kravis schema note"},
	"search":    {example: "  kravis search bluefield"},
	"changes":   {example: "  kravis changes --since 2026-11-24"},
	"daily":     {example: "  kravis daily"},

	// Users.
	"user create": {
		long: "The ID is us_ and the key: us_pam. A user is a human or an agent, and works for one holder, an own " +
			"organization; neither ever changes. An agent needs a handler: a live human of the same holder, who " +
			"answers for it and never changes.",
		example: `  kravis user create pam-agent-task-worker \
    --agent \
    --holder org_dunder-mifflin \
    --handler us_pam \
    --name "Task worker"`,
	},
	"user list": {
		long:    "Users are sorted by name, compared as its slug; a user without a name sorts by its ID.",
		example: "  kravis user list",
	},
	"user get": {
		long:    "Users are shared: anyone can read every holder's users.",
		example: "  kravis user get us_pam-agent-task-worker",
	},
	"user update": {
		long: "A user is deactivated with --live=false, not deleted. That is refused with REFERENCED while the user " +
			"is the handler of a live agent, the assignee or agent of a live task, or a manager of a live deal. Deactivating the last live human " +
			"of a holder is refused, so someone can still act for it. The holder, the kind and an agent's handler never change.",
		example: `  kravis user update us_pam-agent-task-worker \
    --name "Proposal writer"`,
	},
	"user delete": {
		long:    "A user that a record refers to cannot be deleted: deactivate it with update --live=false instead.",
		example: "  kravis user delete us_pam-agent-task-worker",
	},

	// Organizations.
	"organization create": {
		long: "The ID is org_ and the name as a slug. Each domain deduplicates: a create with a known domain returns " +
			"that organization, with outcome existing, or DEDUP_CONFLICT when the name differs. --own marks an organization whose work is managed in Kravis, " +
			"so it can be a holder.",
		example: `  kravis organization create \
    --name "Harbor Lane Studio" \
    --domain harborlane.example`,
	},
	"organization list": {
		long:    "Organizations are sorted by name, compared as its slug. They are shared by every holder.",
		example: "  kravis organization list",
	},
	"organization get": {
		long:    "Organizations are shared: anyone can read them.",
		example: "  kravis organization get org_bluefield-foods",
	},
	"organization update": {
		long: "--domain and --remove-domain add and remove domains; no flag replaces the whole list. The own mark " +
			"cannot be removed while the organization is a holder. The ID never changes, even with a new name.",
		example: `  kravis organization update org_harbor-lane-studio \
    --domain harborlane-studio.example`,
	},
	"organization delete": {
		long:    "An organization that a record refers to cannot be deleted: that is REFERENCED, with those records in details.referrers.",
		example: "  kravis organization delete org_harbor-lane-studio",
	},

	// People.
	"person create": {
		long: "A person has a name, an email or both. The ID is pe_ and the name as a slug, or the email when there " +
			"is no name. Each email deduplicates: a create with a known email returns that person, with outcome " +
			"existing, or DEDUP_CONFLICT when the name differs. An email works as an alias wherever a person ID is accepted. " +
			"--phone takes [type[,type…]:]number[;ext=N], kept in the order given: the first is the main one. Types are " +
			"the vCard 4.0 ones: work, home, text, voice, fax, cell, video, pager, textphone; a phone may have none. A " +
			"phone never deduplicates or works as an alias: two people may share one.",
		example: `  kravis person create \
    --name "Marco Silva" \
    --email marco.silva@bluefield.example \
    --phone "work,cell:+1 202 555 0143" \
    --phone "work:+1 202 555 0100;ext=12"`,
	},
	"person list": {
		long:    "People are sorted by name, compared as its slug; a person without a name sorts by their smallest email.",
		example: "  kravis person list",
	},
	"person get": {
		long:    "Any of the person's emails works in place of the ID.",
		example: "  kravis person get laura.mendez@bluefield.example",
	},
	"person update": {
		long: "--email and --remove-email add and remove emails; no flag replaces the whole list. The ID never " +
			"changes, even with a new name. --phone adds a phone at the end of the list; a phone the person has, the " +
			"same number and extension, keeps its place and takes the types given; without types it has none. " +
			"--remove-phone takes number[;ext=N]: give the extension too, since +1 202 555 0100 does not remove " +
			"+1 202 555 0100;ext=12. To make another phone the main one, remove the phones before it and add them " +
			"back, with their types.",
		example: `  kravis person update pe_marco-silva \
    --email marco@bluefield.example \
    --phone "home:+1 202 555 0178" \
    --remove-phone "+1 202 555 0100;ext=12"`,
	},
	"person delete": {
		long:    "A person that a record refers to, as a participant, a party, a subject or a related record, cannot be deleted: that is REFERENCED.",
		example: "  kravis person delete pe_marco-silva",
	},
	"person affiliation add": {
		long: "A person has at most one affiliation per organization. On a pair that exists, add updates the title; " +
			"--title \"\" clears it.",
		example: `  kravis person affiliation add \
    pe_marco-silva org_bluefield-foods \
    --title "Logistics Manager"`,
	},
	"person affiliation remove": {
		long:    "The person and the organization stay; only the link between them goes.",
		example: "  kravis person affiliation remove \\\n    pe_marco-silva org_bluefield-foods",
	},

	// Interactions.
	"interaction create": {
		long: "The ID is it_, the date it occurred in the workspace timezone and the subject as a slug. A source " +
			"reference identifies the original, such as an email's Message-ID: recording the same email again " +
			"returns the existing interaction. The direction is outbound unless you say inbound, and the initiator " +
			"is never inferred. The summary lives in a .md file next to the record.",
		example: `  echo "Laura wants a proposal by Friday." | kravis interaction create \
    --channel call \
    --occurred-at 2026-11-10T14:00:00Z \
    --subject "Intro call" \
    --participant pe_laura-mendez \
    --deal dl_bluefield-foods \
    --summary-file -`,
	},
	"interaction list": {
		long: "Interactions are sorted by when they occurred, newest first. --deal also matches the interactions " +
			"linked only to a project tied to that deal. A person's outreach in a month is --direction outbound " +
			"--initiated-by <user> --from <first day> --to <last day>.",
		example: `  kravis interaction list \
    --participant pe_laura-mendez`,
	},
	"interaction get": {
		long:    "The compact view leaves out the deals, the projects and the summary: add them with --fields, or pass --full.",
		example: "  kravis interaction get it_2026-11-10-intro-call",
	},
	"interaction update": {
		long: "Each list has a flag to add and a --remove- flag to take away; no flag replaces a whole list. The ID " +
			"never changes, even with a new subject.",
		example: `  kravis interaction update it_2026-11-10-intro-call \
    --ref email:message:intro-001@bluefield.example`,
	},
	"interaction delete": {
		long: "An interaction that a task comes from cannot be deleted: that is REFERENCED, and the hint names the " +
			"steps to take instead.",
		example: "  kravis interaction delete it_2026-11-10-intro-call",
	},

	// Tasks.
	"task create": {
		long: "A new task starts in todo. Its assignee is a live human of your holder, and its agent, if any, one " +
			"the assignee handles. A task created with --interaction has a purpose, follow-up by default, and there " +
			"is one per interaction and purpose: creating it again returns the existing task. A task has at most one " +
			"parent, a project or a deal, fixed at creation; with --interaction and no parent it takes the " +
			"interaction's project or deal when there is exactly one. Without --assignee, a task with a deal, its own " +
			"or its project's, goes to the deal's first manager; changing the managers later does not reassign it.",
		example: `  kravis task create \
    --title "Send Laura the proposal" \
    --assignee us_pam \
    --agent us_pam-agent-task-worker \
    --interaction it_2026-11-10-intro-call \
    --due 2026-11-20`,
	},
	"task list": {
		long: "Tasks are sorted by due date, soonest first, with the tasks without one last. --deal and --related-to " +
			"also match the tasks of a deal's projects, and --related-to matches tasks whose source interaction has " +
			"the record as a participant.",
		example: "  kravis task list --assignee us_pam",
	},
	"task get": {
		long:    "The compact view leaves out the related records and the description: add them with --fields, or pass --full.",
		example: "  kravis task get tk_01jdx7v3k2f9q8w4e6r5t2y1u0",
	},
	"task status": {
		long: "This is the only way to change a task's status. A live status is refused while the task's project " +
			"is closed: reopen the project first. The same status returns unchanged.",
		example: "  kravis task status tk_01jdx7v3k2f9q8w4e6r5t2y1u0 done",
	},
	"task update": {
		long: "update cannot change or clear the parent: to fix a wrong one, delete the task and create it again. " +
			"--status is refused here: use kravis task status.",
		example: `  kravis task update tk_01jdx7v3k2f9q8w4e6r5t2y1u0 \
    --due 2026-11-27`,
	},
	"task delete": {
		long:    "To stop a task without losing it, move it to a status of the canceled category with kravis task status instead.",
		example: "  kravis task delete tk_01jdx7v3k2f9q8w4e6r5t2y1u0",
	},

	// Deals.
	"deal create": {
		long: "The ID is dl_ and the first party's ID without its prefix: dl_bluefield-foods. A second deal with the same " +
			"party gets -2, then -3, and the ID never changes, even if that party leaves the deal. A deal has no natural " +
			"key, so repeating a create makes another deal: if a call times out, list the party's deals before you try again.\n\n" +
			"--slug <slug> sets the ID instead: dl_ and the slug, lowercase words joined by hyphens, such as " +
			"dl_bluefield-supply. It is refused with DEDUP_CONFLICT when a deal has that ID, live or not, so a repeated " +
			"create with the same --slug makes no second deal. The ID never changes after creation.\n\n" +
			"The stage defaults to the pipeline's first, prospect. A lost stage is refused here: record a loss with " +
			"kravis deal stage, which takes the reason. Repeating --party is refused too; add the other parties with " +
			"kravis deal party add.\n\n" +
			"--manager names a human of your holder who leads the relationship; repeat it for several, the main one " +
			"first. The deal's new tasks go to the first manager when they are created without --assignee.",
		example: `  kravis deal create \
    --party org_bluefield-foods \
    --role client \
    --holder-role seller \
    --name "Bluefield supply contract"

  # Choose the ID: dl_bluefield-renewal
  kravis deal create \
    --party org_bluefield-foods \
    --role client \
    --holder-role seller \
    --slug bluefield-renewal`,
	},
	"deal list": {
		long: "Deals are sorted by name, compared as its slug; a deal without a name sorts by its ID. Only live deals, " +
			"those in an ongoing stage, are listed unless you pass --all, --stage or --category.",
		example: "  kravis deal list",
	},
	"deal get": {
		long: "The compact view leaves out the pipeline, the parties and the description: add them with --fields, " +
			"or pass --full.",
		example: `  kravis deal get dl_bluefield-foods \
    --fields parties`,
	},
	"deal stage": {
		long: "This is the only way to change a deal's stage, and it may move to any stage of the pipeline, in any order. " +
			"A stage of the lost category needs --reason, one of the catalog's lost reasons; --reason with any other " +
			"stage is refused. A move out of the lost category clears the reason, and a move from lost to lost with " +
			"another reason replaces it. The same stage with the same reason returns unchanged.",
		example: `  kravis deal stage dl_bluefield-foods lost \
    --reason price

  # Refused: a lost stage without a reason
  kravis deal stage dl_bluefield-foods lost`,
	},
	"deal party add": {
		long: "A party is a person (ID or email) or an organization, at most once per deal, and the roles are optional. " +
			"On a party the deal already has, add adds the roles it lacks, and returns unchanged when it has them all. " +
			"Your holder cannot be a party.",
		example: `  kravis deal party add \
    dl_bluefield-foods pe_laura-mendez \
    --role buyer`,
	},
	"deal party remove": {
		long: "Without --role it removes the party; with it, only that role, and the party stays even with no roles left. " +
			"A party or a role that is not on the deal is NOT_FOUND.",
		example: `  kravis deal party remove \
    dl_bluefield-foods pe_laura-mendez \
    --role buyer`,
	},
	"deal update": {
		long: "The stage changes only with kravis deal stage: --stage is refused here, with a hint. live cannot be set " +
			"either: it follows the stage's category.",
		example: `  kravis deal update dl_bluefield-foods \
    --name "Bluefield 2027 supply contract"`,
	},
	"deal delete": {
		long: "A deal that another record refers to cannot be deleted: that is REFERENCED, with those records in " +
			"details.referrers.",
		example: "  kravis deal delete dl_bluefield-foods",
	},

	// Projects.
	"project create": {
		long: "The ID is pr_ and the name as a slug; a name taken already gets -2 and a SIMILAR_EXISTS warning. A " +
			"project is created live, tied to at most one deal, and a deal may have many projects.",
		example: `  kravis project create \
    --name "Bluefield onboarding" \
    --deal dl_bluefield-foods`,
	},
	"project list": {
		long:    "Projects are sorted by name, compared as its slug. Only live projects are listed unless you pass --all.",
		example: "  kravis project list",
	},
	"project get": {
		long:    "The compact view leaves out the related records and the description: add them with --fields, or pass --full.",
		example: "  kravis project get pr_bluefield-onboarding",
	},
	"project close": {
		long: "A project with live tasks cannot be closed: that is REFERENCED, with the tasks in details.referrers. " +
			"--cancel-tasks first moves each of them to the first status of the canceled category, then closes the " +
			"project, and lists them in canceled_tasks; repeating it after a partial failure finishes the rest. " +
			"Closing a closed project returns unchanged.",
		example: "  kravis project close pr_bluefield-onboarding",
	},
	"project reopen": {
		long:    "Reopening a live project returns unchanged.",
		example: "  kravis project reopen pr_bluefield-onboarding",
	},
	"project update": {
		long: "--deal changes the deal at any time: a task in the project takes its deal from the project, so none " +
			"can disagree. live cannot be set here: use kravis project close and kravis project reopen.",
		example: `  kravis project update pr_bluefield-onboarding \
    --related pe_laura-mendez`,
	},
	"project delete": {
		long:    "A project that a record refers to cannot be deleted: that is REFERENCED, with those records in details.referrers.",
		example: "  kravis project delete pr_bluefield-onboarding",
	},

	// Notes.
	"note create": {
		long: "A note is about at least one subject: a person (ID or email), an organization, a deal or a project; " +
			"deals and projects must be of your holder. The text is required and lives in a .md file next to the " +
			"record. A note is always live: one that is no longer useful is deleted.",
		example: `  echo "Laura prefers calls after 3pm." | kravis note create \
    --subject pe_laura-mendez \
    --text-file -`,
	},
	"note list": {
		long:    "Notes are sorted by when they were created, newest first.",
		example: "  kravis note list --related-to pe_laura-mendez",
	},
	"note get": {
		long:    "The compact view shows an excerpt, the first line of the text: --full returns the whole text.",
		example: "  kravis note get nt_01jdx7v3k2f9q8w4e6r5t2y1u1",
	},
	"note update": {
		long: "--subject and --remove-subject add and remove subjects, never below one.",
		example: `  kravis note update nt_01jdx7v3k2f9q8w4e6r5t2y1u1 \
    --subject org_bluefield-foods`,
	},
	"note delete": {
		long:    "Nothing refers to a note, so a note can always be deleted.",
		example: "  kravis note delete nt_01jdx7v3k2f9q8w4e6r5t2y1u1",
	},
}

// applyHelp sets each command's long help and examples from commandHelp.
func applyHelp(c *cobra.Command) {
	path := strings.TrimPrefix(strings.TrimPrefix(c.CommandPath(), c.Root().Name()), " ")
	if h, ok := commandHelp[path]; ok {
		if h.long != "" {
			c.Long = h.long
		}
		c.Example = h.example
	}
	for _, sub := range c.Commands() {
		applyHelp(sub)
	}
}
