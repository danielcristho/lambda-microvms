# MicroVMs: Creating Stateful Chatrooms and Multiplayer Games

Yesterday, I was working on a project with [Flet](https://flet.dev), a framework for building apps in Python. That project needs WebSockets and real-time events, which raised a question: can I deploy a Flet app on AWS and use Lambda MicroVMs to run its backend?

To find out, I picked Flet for this post too. I'll build a simple chatroom where people can talk, share files through the chat, and play tic-tac-toe. The frontend is a static Flet app on AWS Amplify, and each chatroom runs in its own MicroVM.

A chat and a game both need a server with memory: who is online, what was said, whose turn it is. A Lambda function has no place to keep that between requests, so a common serverless design pushes every message through a database. With Lambda MicroVMs, each room can have a small server with its own memory, and AWS can suspend that server when nobody talks.

In the previous post, [MicroVMs as AI Agent Sandboxes](https://danielcristho.site/blog/lambda-agent-sandboxes/), a MicroVM ran code for an agent. This time, a MicroVM hosts a room full of people.

## TL;DR

- Lambda MicroVMs work as stateful rooms for a Flet app, one MicroVM per room, with chat and game state in memory.
- A suspended room came back with the same tic-tac-toe board, and a join took 3.12 s, against 4.30 s for a new MicroVM.
- State is gone once the MicroVM terminates, so keep important data in a database.

## Why a MicroVM?

A Lambda function and a MicroVM do different jobs in this project:

| | Lambda function | Lambda MicroVM |
|---|---|---|
| Job | Groups, invites, join | Chat and game server |
| Lifetime | One request | Up to 8 hours in this setup |
| State | None, data go to DynamoDB | In memory |
| Connection | HTTP through API Gateway | WebSocket from the browser |

API Gateway WebSocket APIs with Lambda and DynamoDB can run a chat app too. With that design, connection IDs and game state live in a table, and each move reads and writes that table. With a MicroVM, a Python list holds the board.

## Architecture and tech stack

The architecture has three layers. The frontend serves the app and signs users in, the control plane manages groups, and the rooms layer runs one MicroVM per group plus a shared lobby.

![Architecture](assets/architecture.png)

1. The browser loads the Flet app from Amplify.
2. The user signs in with Cognito and gets an ID token.
3. The app calls the API to join a room.
4. The API finds or starts the MicroVM for that room, and returns an endpoint and a token.
5. The browser opens a WebSocket to the MicroVM.
6. Files go from the browser to S3.

DynamoDB stores groups, members, and the MicroVM ID of each room. No chat message goes there. The table below holds one group with one member, plus the lobby.

![Rooms table in DynamoDB](assets/dynamodb.png)

The stack has three parts: AWS services, application code, and infrastructure as code. Lambda appears twice, once for the stateless API and once for the stateful rooms.

![Tech stack](assets/tech-stack.png)

- **Flet** builds the web UI in Python. The static build runs in the browser through [Pyodide](https://pyodide.org), a port of CPython to WebAssembly. Amplify hosts the files.
- **Python** with `websockets` runs the chat server inside each MicroVM.
- **Go** runs the API in a Lambda function behind API Gateway, and defines the AWS CDK stacks.

## Joining a room

A join passes two checks. The API checks group membership before it hands out a MicroVM token, and the chat server checks the Cognito ID token before it accepts a user. The flow below shows both checks.

![Join and chat flow](assets/flow.png)

A new user creates an account first:

![Sign up form](assets/signup-form.png)

After sign-in, everyone lands in the lobby. Here, two users say hi from two browser windows:

![Lobby with two users](assets/lobby.png)

If the room has no live MicroVM, the API starts one with an idle policy:

```go
MaximumDurationInSeconds: aws.Int32(8 * 3600),
IdlePolicy: &types.IdlePolicy{
	MaxIdleDurationSeconds:   aws.Int32(600),
	SuspendedDurationSeconds: aws.Int32(3600),
	AutoResumeEnabled:        aws.Bool(true),
},
```

A room suspends after 10 idle minutes and can stay suspended for one hour. A new connection in that hour wakes it up.

The logs show one MicroVM per room. Both users join the lobby on `microvm-b0cd...`, then move to a group on `microvm-c6b3...`:

![Room logs](assets/logs-rooms.png)

### WebSocket from the browser

A MicroVM endpoint expects an auth token. Browsers can't add headers to a WebSocket, so the token travels as a subprotocol:

```python
protocols = to_js([
    "lambda-microvms",
    f"lambda-microvms.authentication.{token}",
    f"lambda-microvms.port.{port}",
])
self.ws = js.WebSocket.new(f"wss://{host}/", protocols)
```

One gotcha: a token with a space or a line break fails with `SyntaxError: An invalid or illegal string`. Strip whitespace before you connect.

The first message must be `join` with the Cognito ID token. The server takes the username from the token, so a client can't pick someone else's name. A bad token closes the connection with code `4401`, a custom WebSocket code modeled on HTTP 401.

## Chat and files

The server keeps members and the last 50 messages in two variables:

```python
members = {}                 # websocket -> username
history = deque(maxlen=50)
```

A chat message goes into `history`, then to every member. Someone who joins late gets the history first.

File content skips the MicroVM:

1. The client asks the room for an upload link.
2. The room returns a presigned S3 URL, valid for 5 minutes.
3. The browser uploads the file to S3.
4. The room posts a file message with a download link.

Download links expire after one hour. For that reason, the history stores the S3 key and signs a new link on each replay.

In the next screenshot, two users share a group. One asks for a report, and the other sends a PDF.

![Group chat with a file](assets/group.png)

The PDF or upload files go to S3 bucket:

![Uploaded file in S3](assets/s3.png)

## Tic-tac-toe

The game shows why one shared memory helps. Two members take the X and O seats, and the rest of the room watches.

The server decides every move:

```python
if players.get(turn) != user:
    return "Not your turn"
if not isinstance(cell, int) or not 0 <= cell < 9 or board[cell]:
    return "Pick an empty cell"
board[cell] = turn
winner = check()
turn = "O" if turn == "X" else "X"
```

The client sends an action and draws the board it gets back. A modified client can't play out of turn or overwrite a cell. The game also needs no lock and no database transaction, because one process handles all moves in a room.

In the recording below, both players see each move on their own board until one of them wins.

![Tic-tac-toe between two players](assets/tictactoe.gif)

## Suspend and resume

A suspend keeps the memory of the MicroVM. To test that, two players started a game, the MicroVM was suspended mid-game, and the players joined the room again.

The board came back with every mark in place. The MicroVM had the same ID and the same start time, so the room had resumed instead of starting over. The project has no save or load code for the game.

## How long does a join take?

The benchmark created 5 groups and measured each join from Indonesia to `us-east-1`. A join has two steps: the API call, and the WebSocket until the room answers `joined`. All numbers are medians.

| Join | API | WebSocket | Total |
|---|---|---|---|
| Cold (new MicroVM) | 2.67 s | 1.62 s | 4.30 s |
| Warm (running) | 1.08 s | 1.50 s | 2.56 s |
| Resume (suspended) | 1.05 s | 2.04 s | 3.12 s |

- A cold join adds about 1.6 s to the API step, since the API waits for a new MicroVM.
- A resume adds about 0.5 s to the WebSocket step, since the connection wakes the MicroVM.
- A warm join takes 2.56 s, and distance to the region is part of that. Expect other numbers from another location.

With 5 samples per case, treat these numbers as a hint, not a guarantee.

## Limitations

- **State can disappear.** History and games are lost when a MicroVM terminates: after 8 hours, or after one hour in suspend. Store messages in DynamoDB if users need them later.
- **Two first joins can race.** If two users open a new room at the same moment, each request can start a MicroVM. A conditional write in DynamoDB would fix that.
- **Running rooms keep the old image.** After a deploy, terminate the room MicroVMs to pick up new code.
- **The 10 MB file limit is soft.** The server checks the size that the client reports. A presigned POST can enforce the limit in S3.
- **CORS allows every origin.** Restrict it to the Amplify domain in production.

## Try it

You need Go, `uv`, `just`, `jq`, the AWS CLI, and the AWS CDK. The code is on [GitHub](https://github.com/danielcristho/lambda-microvms/tree/main/flet-chatroom-microvms).

```bash
just deploy       # all stacks
just deploy-web   # build the Flet app and upload it to Amplify
```

The first `just deploy` took about 7 minutes. The end of the output shows the API URL:

![Output of just deploy](assets/just-deploy.png)

Next, `just deploy-web` packs the Flet app, uploads it, and prints the app URL:

![Output of just deploy-web](assets/just-deploy-web.png)

The Amplify console shows the app as deployed:

![Amplify console](assets/amp-console-1.png)

Clean up when you finish. `just list` shows the room MicroVMs, `just terminate <id>` stops one, and `just destroy` removes the stacks:

```bash
just list
just terminate <id>
just destroy
```

## Conclusion

A MicroVM per room keeps the code small. Chat history is a `deque`, a game board is a list, and both live in the memory of one process. In the suspend test, the board survived without a database.

The trade-off is durability. Use MicroVM memory for state that a room can afford to lose, such as a casual game or a short chat. Use a database for the rest.
