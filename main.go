package main

import (
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"latest-yt/bot"
	"latest-yt/database"
	"latest-yt/youtube"

	"github.com/joho/godotenv"
)

func main() {
	discordToken := flag.String("token", "", "Discord bot token (or set DISCORD_TOKEN env var)")
	youtubeAPIKey := flag.String("youtube-key", "", "YouTube API key (or set YOUTUBE_API_KEY env var)")
	dbPath := flag.String("db", "bot.db", "Path to SQLite database file")
	checkInterval := flag.Duration("interval", 60*time.Minute, "Interval between YouTube checks (e.g., 5m, 1h)")
	flag.Parse()

	err := godotenv.Load()
	if err != nil {
		log.Fatal("Error loading .env file")
	}

	if *discordToken == "" {
		token := os.Getenv("DISCORD_TOKEN")
		if token == "" {
			log.Fatal("Discord token is required. Set -token flag or DISCORD_TOKEN environment variable")
		}
		*discordToken = token
	}
	if *youtubeAPIKey == "" {
		key := os.Getenv("YOUTUBE_API_KEY")
		if key == "" {
			log.Fatal("YouTube API key is required. Set -youtube-key flag or YOUTUBE_API_KEY environment variable")
		}
		*youtubeAPIKey = key
	}

	db, err := database.NewDB(*dbPath)
	if err != nil {
		log.Fatalf("Failed to initialize database: %v", err)
	}
	defer db.Close()

	log.Println("Database initialized successfully")

	youtubeService := youtube.NewService(*youtubeAPIKey)
	log.Println("YouTube service initialized")

	discordBot, err := bot.NewBot(*discordToken, db, youtubeService, *checkInterval)
	if err != nil {
		log.Fatalf("Failed to create bot: %v", err)
	}

	if err := discordBot.Start(); err != nil {
		log.Fatalf("Failed to start bot: %v", err)
	}

	log.Printf("Bot started! Checking for new videos every %v.  Press CTRL-C to exit.", *checkInterval)
	sc := make(chan os.Signal, 1)
	signal.Notify(sc, syscall.SIGINT, syscall.SIGTERM, os.Interrupt, os.Kill)
	<-sc
}
