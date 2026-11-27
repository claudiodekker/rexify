# rexify

Run a program in Rex and keep using it in the terminal you started it from, so you can pick it up from Rex on another
device.

```sh
rexify claude
```

The program runs in a Rex pane, and this terminal shows it and types into it as if it ran here. Open the pane in Rex on
another device to carry on there, and type in this terminal again to take it back.

## Requirements

- macOS with Rex installed and running.

## Install

Download the latest release:

```sh
mkdir -p ~/.local/bin
curl -fsSL https://github.com/claudiodekker/rexify/releases/latest/download/rexify -o ~/.local/bin/rexify.download
chmod +x ~/.local/bin/rexify.download
mv ~/.local/bin/rexify.download ~/.local/bin/rexify
```

Run the same commands again to update. The download replaces `rexify` in one step, so programs already running carry on
with the version they started with, and new ones use the update.

## Usage

```
rexify [--quiet] [--session NAME] PROGRAM [ARGS...]
```

Put rexify's flags before the program. Everything from the program on is passed to it unchanged, so
`rexify claude --resume` runs `claude --resume`.

- `--session NAME` names the Rex session the program opens in. Without it, the session is named after the terminal
  rexify runs in, from `TERM_PROGRAM`, such as `ghostty` or `iTerm.app`, or `Rex` when that is unset.
- `--quiet` keeps Rex from notifying when the program reports that it is blocked, failed or done. Rex still shows when
  it is busy. Use it when the terminal you run rexify in already notifies about the program.

Without a terminal on both ends, such as in a script or a pipe, rexify runs the program right there, outside Rex.

## How it behaves

- Each project gets one tab in the session, named after its Git repository, or after the folder outside Git. Every
  worktree of a repository shares its tab. Each program opens in that tab as a pane named after its folder.
- The program runs in this terminal's folder with this terminal's environment.
- The pane takes this terminal's size while you type here. When you take over from Rex on another device, it takes that
  device's size until you type here again.
- Closing this terminal closes the program's pane in Rex and ends the program. Closing the pane in Rex ends rexify here.
  A project's tab closes with its last pane, and the session closes with its last tab.
- With `--quiet`, Rex lists the program in the tab as `rexify`, not as the program.

## Example: agents in Orca

Orca can start each agent session through rexify, so every agent opens in Rex as well as in Orca. Orca already notifies
about its agents, so use `--quiet`.

1. In Orca, open Settings, then Agents, and choose the agent, such as Claude Code.
2. Set its command to the full path of `rexify`, then `--quiet`, then the command Orca normally runs for that agent:

   ```
   /Users/you/.local/bin/rexify --quiet claude
   ```

3. Start a new session of the agent. It opens in a Rex session named "Orca", in its project's tab, and the Orca pane
   shows it.

Orca's account profiles, status updates and other agent features keep working, because the agent runs with the Orca
pane's folder and environment. Orca splits the command field on spaces, so keep `rexify` at a path without spaces.
Clear the field to go back to running the agent in Orca directly.

## Development

Building from source needs Go 1.26 or newer:

```sh
git clone https://github.com/claudiodekker/rexify.git
cd rexify
go build -o bin/rexify .
go test ./...
```

To try your own build, run `bin/rexify` in place of `rexify`. The end-to-end tests run real programs in Rex, in a session
of their own, and are skipped when Rex isn't running.

A release is a semver tag, such as `v1.2.3`, with one macOS binary for Apple silicon and Intel attached. The build sets
the version that rexify reports to Rex:

```sh
version=1.2.3
flags="-X github.com/claudiodekker/rexify/internal/rex.Version=$version"

GOOS=darwin GOARCH=arm64 go build -ldflags "$flags" -o bin/rexify-arm64 .
GOOS=darwin GOARCH=amd64 go build -ldflags "$flags" -o bin/rexify-amd64 .
lipo -create -output bin/rexify bin/rexify-arm64 bin/rexify-amd64
gh release create "v$version" bin/rexify --generate-notes
```

## License

MIT. See [LICENSE](LICENSE).
