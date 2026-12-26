# Zattlebone

A multiplayer wireframe tank game in the style of the 1980 arcade game Battlezone, played in the terminal over SSH. 100% vibe coded.

```bash
ssh zattlebone.online -p 31313
```
![loading screen](docs/gifs/welcome.gif)

## Gameplay

![tank selection](docs/gifs/tanks.gif)

![in game battles](docs/gifs/battle.gif)

## Run the server

```
$ go build -o zattlebone ./cmd/zattlebone
$ ./zattlebone -help
Usage of ./zattlebone:
  -addr string
    	address to listen on (default ":2222")
  -admins string
    	file of public keys that may give admin commands (default: admins in your config folder)
  -arena string
    	always play in valley, canyon, city or ring (default: a new one each round)
  -cpu string
    	CPU skill: easy, normal, hard, or adaptive (default "adaptive")
  -data string
    	high score and record file (default: scores.json in your config folder)
  -fps int
    	frames per second (default 30)
  -idle duration
    	remove players after this long without a key; 0 never does (default 1m0s)
  -key string
    	host key file (default: in your config folder, made on first run)
  -log string
    	log file (default: zattlebone.log in your config folder)
  -mode string
    	ffa (everyone for themselves), teams, coop (players against CPUs), ctf (capture the flag) or hill (hold the hill) (default "ffa")
  -per-ip int
    	players allowed from one address; 0 for no limit (default 4)
  -players string
    	file of public keys; if given, only they and admins may play
  -rate int
    	most kilobytes a second to send to each player, for less traffic at fewer frames; 0 for no limit
  -stats
    	keep players' records by their SSH keys (default true)
  -win int
    	to win a round: kills (10; doubled for teams and coop), captures in ctf (3) or seconds in hill (60); 0 never ends (default -1)
```

Server data is stored in `~/.config/zattlebone` (admin keys, logs, scores/records). By default anyone can connect, to only permit specific players use the `-players` flag when starting the server.

The server logs the username and IP address of everyone who connects.

Each player uses up to about 25 MB of bandwidth a minute at 266x80, and less in smaller terminals. Use `-rate` to limit it: `-rate 200` keeps each player to about 12 MB a minute, but busy scenes may drop frames.

## Tanks
| Tank | Speed | Turning | Shell speed | Range | Reload | Hits to destroy |
|---|---|---|---|---|---|---|
| Scout | 19 | 1.25 | 75 | 80 | 0.5 s | 1 |
| Standard | 14 | 0.9 | 75 | 120 | 0.5 s | 1 |
| Heavy | 9.5 | 0.6 | 65 | 120 | 1.2 s | 2 |
| Lancer | 12 | 0.65 | 120 | 150 | 1.5 s | 1 |

Each tank has an ability on E:

| Tank | Ability | Lasts | Ready again after |
|---|---|---|---|
| Scout | Dash: short movement boost | 0.7 s | 8 s |
| Standard | Smoke: a cloud ahead. Nobody sees tanks through it or from inside it, missiles lose their lock, and guns do not tilt to them, but shells pass and radar still works | 7 s | 15 s |
| Heavy | Front shield: stops shells and missiles from ahead | 3 s | 12 s |
| Lancer | Zoom: a closer look, finer steering, and a lead mark on moving targets | 4 s | 8 s |

## Modes
- `ffa`: everyone for themselves.
- `teams`: two sides; the kills of each count together.
- `coop`: players against CPUs.
- `ctf`: drive over the enemy's flag, then bring it to your own base
- `hill`: king of the hill

## Admin commands

Permit admins by adding your publickey to the `admins` file in the config directory.
```bash
mkdir -p ~/.config/zattlebone
cat ~/.ssh/id_ed25519.pub >> ~/.config/zattlebone/admins
```
Admin commands:
| Command | Does |
|---|---|
| `who` | lists who is connected, with their addresses |
| `say TEXT` | shows a line on every screen |
| `kick NAME` | disconnects a player |
| `ban NAME [MINUTES]` | also refuses their key and address, for an hour or as long as you say |
| `unban` | lifts every ban and block |
| `mode NAME [WIN]` | changes the mode and starts a round |
| `arena NAME` | stays in one arena; `arena all` takes turns again |
| `team NAME` | moves a player to the other side in `teams`, `ctf` or `hill`; the next round may even up the sides again |
| `cpu SKILL` | changes how good the CPUs are, without a new round |
| `next` | starts a new round |
| `stop [SECONDS]` | counts down on every screen, then stops the server; `stop off` cancels |

## Controls
| Key | Does |
|---|---|
| W/S or up/down | drive |
| A/D or left/right | turn |
| Space | fire |
| E | use your tank's ability |
| C | switch tanks |
| R | ping a spot on the map |
| Tab | scoreboard |
| B | beeps on or off |
| Esc | close an open list |
| Esc twice | quit |
| / | admin commands, for admins |

## Best terminal clients

Some terminals don't send key release events which makes the game feel a little more laggy. Ghostty and kitty send the release events and work pretty well. Ideally connect with at least a 266x80 size terminal for best graphics. The smallest that can join is 80x24.

## License
MIT. See [LICENSE](LICENSE).
