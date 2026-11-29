# Quickstart

Install the binary:

```sh
go install github.com/diegomarino/kravis/cmd/kravis@latest
```

Start in an empty folder. Pam sets up her workspace, registers one of her agents and logs an intro call with Laura Mendez, of Bluefield Foods.

```sh
# Create the workspace as Pam
kravis init --timezone America/New_York \
  --organization "Dunder Mifflin" \
  --user pam --user-name "Pam Beesly" \
  --user-email pam.beesly@dundermifflin.example

# Register the agent that works Pam's tasks
kravis user create "pam-agent-task-worker" --agent \
  --holder org_dunder-mifflin --handler us_pam

# Add the client company and Laura to the directory
kravis organization create --name "Bluefield Foods" --domain bluefield.example
kravis person create --name "Laura Mendez" \
  --email laura.mendez@bluefield.example

# Record the call
kravis interaction create --channel call \
  --occurred-at 2026-11-10T14:00:00Z \
  --subject "Intro call" \
  --participant pe_laura-mendez

# Create the follow-up for Pam, worked by her agent
kravis task create --title "Send Laura the proposal" \
  --assignee us_pam --agent us_pam-agent-task-worker \
  --interaction it_2026-11-10-intro-call \
  --due 2026-11-20

# See the open work
kravis task list
```

Each command wrote one JSON file under `records/`. Look in `records/users/` to see Pam and her agent.
