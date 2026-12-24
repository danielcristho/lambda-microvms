# Flet chatroom on Lambda MicroVMs

A chatroom with groups, file sharing, and a tic-tac-toe game. The frontend is a static Flet app on Amplify. Each room runs in its own Lambda MicroVM, with chat and game state in memory.

## Stacks

| Stack | Folder | What it creates |
|---|---|---|
| `chat-storage-stack` | `stacks/storage` | S3 bucket for attachments, files expire after 7 days |
| `chat-auth-stack` | `stacks/auth` | Cognito user pool, and a pre sign-up Lambda (`cmd/presignup`) that confirms new users |
| `chat-room-stack` | `stacks/room` | Chat server image (`images/chat`): Python, `websockets` |
| `chat-api-stack` | `stacks/api` | HTTP API, Go Lambda (`cmd/api`), and the DynamoDB table for groups and members |
| `chat-web-stack` | `stacks/web` | Amplify app for the Flet build (`web/`) |

## Requirements

- AWS CLI v2 with the `lambda-microvms` commands, AWS CDK CLI, Go 1.26
- `just`, `jq`, `uv`, `curl`, and `zip`

## Run

```sh
just deploy       # build the Lambdas, deploy all five stacks (about 7 minutes)
just deploy-web   # build the Flet app, upload it to Amplify, print the URL
just list         # room MicroVMs and their state
just logs         # chat server logs
```

Open the URL, sign up, and you land in the lobby. Create a group and invite another user to chat and play. The invited user clicks the refresh button to see the group.

To run the frontend on `http://localhost:8000` against the deployed API, use `just web`.

After a change to `images/chat`, terminate the running rooms. A running MicroVM keeps the image it started with.

## Benchmark

```sh
uv run --no-project --with websockets python bench/bench.py cold 5   # new groups, cold and warm joins
uv run --no-project --with websockets python bench/bench.py resume   # suspend the MicroVMs first
```

## Clean up

Terminate any running or suspended MicroVM first. An image in use fails to delete.

```sh
just list
just terminate <id>
just destroy
```

## Config

- Region: `main.go`, `justfile`
- Idle, suspend, and maximum duration: `cmd/api/main.go`
- History length: `images/chat/room.py`
- File size limit: `images/chat/storage.py`
- CORS origin: `stacks/api/api.go`, allows every origin, restrict it for production
