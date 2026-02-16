# Latest YouTube Discord Bot

YouTube no longer lets you sort search results by upload date. When the option appears, it often does not actually sort by date. This bot exists so you can search YouTube and get results ordered by release date (newest first), and to monitor search terms and get Discord notifications when new videos appear.

## What it does

- Monitor search queries and post to a Discord channel when new videos are found
- Search YouTube with results ordered by date via the API
- Optional role-based access so only certain roles can use the bot

## Requirements

- Go 1.21+
- Discord bot token
- YouTube Data API v3 key
- SQLite (database file is created automatically on first run)

## Setup

1. Clone the repo and run `go mod download`.

2. Set `DISCORD_TOKEN` and `YOUTUBE_API_KEY` (env vars or `-token` and `-youtube-key` flags).

3. Invite the bot with scopes `bot` and `applications.commands`, and permissions to send messages and use slash commands.

4. Run the bot:
   ```bash
   go run main.go
   ```
   Or: `go build -o latest-yt` then `./latest-yt -token YOUR_TOKEN -youtube-key YOUR_KEY`

The SQLite database `bot.db` is created in the current directory when the bot starts. Use `-db path/to/file.db` to change the path.

## Commands (slash commands)

- `/addquery` – Add a search query to monitor; choose the channel for notifications
- `/removequery` – Stop monitoring a query
- `/listqueries` – List monitored queries for the server
- `/search` – Search YouTube with results ordered by date
- `/setrole` – Allow a role to use the bot (admin only)
- `/removerole` – Remove that permission (admin only)

If no roles are set, everyone can use the bot. Admins can always use it.

## Configuration

- `-db` – Database path (default: `bot.db`)
- `-interval` – How often to check for new videos (default: `5m`, e.g. `1h`, `30s`)
