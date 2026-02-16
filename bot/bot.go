package bot

import (
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"latest-yt/database"
	"latest-yt/youtube"

	"github.com/bwmarrin/discordgo"
)

type Bot struct {
	session       *discordgo.Session
	db            *database.DB
	youtube       *youtube.Service
	checkInterval time.Duration
	stopChan      chan struct{}

	queriesMu    sync.RWMutex
	queriesCache map[string]map[string]*database.Query
	rolesMu      sync.RWMutex
	rolesCache   map[string]map[string]bool
}

func NewBot(token string, db *database.DB, youtubeService *youtube.Service, checkInterval time.Duration) (*Bot, error) {
	session, err := discordgo.New("Bot " + token)
	if err != nil {
		return nil, fmt.Errorf("failed to create Discord session: %w", err)
	}

	bot := &Bot{
		session:       session,
		db:            db,
		youtube:       youtubeService,
		checkInterval: checkInterval,
		stopChan:      make(chan struct{}),
		queriesCache:  make(map[string]map[string]*database.Query),
		rolesCache:    make(map[string]map[string]bool),
	}

	if err := bot.loadQueriesFromDB(); err != nil {
		return nil, fmt.Errorf("failed to load queries: %w", err)
	}
	if err := bot.loadRolesFromDB(); err != nil {
		return nil, fmt.Errorf("failed to load roles: %w", err)
	}

	session.AddHandler(bot.onReady)
	session.AddHandler(bot.onMessageCreate)

	session.Identify.Intents = discordgo.IntentsGuildMessages | discordgo.IntentsGuilds

	return bot, nil
}

func (b *Bot) Start() error {
	if err := b.session.Open(); err != nil {
		return fmt.Errorf("failed to open session: %w", err)
	}

	log.Println("Bot is running!")

	go b.monitoringLoop()

	return nil
}

func (b *Bot) Stop() error {
	close(b.stopChan)
	return b.session.Close()
}

func (b *Bot) onReady(s *discordgo.Session, event *discordgo.Ready) {
	log.Printf("Logged in as: %v#%v", s.State.User.Username, s.State.User.Discriminator)

	commands := []*discordgo.ApplicationCommand{
		{
			Name:        "addquery",
			Description: "Add a new YouTube search query to monitor",
			Options: []*discordgo.ApplicationCommandOption{
				{
					Type:        discordgo.ApplicationCommandOptionString,
					Name:        "query",
					Description: "The search query to monitor",
					Required:    true,
				},
				{
					Type:        discordgo.ApplicationCommandOptionChannel,
					Name:        "channel",
					Description: "The channel to send notifications to",
					Required:    true,
				},
			},
		},
		{
			Name:        "removequery",
			Description: "Remove a monitored YouTube search query",
			Options: []*discordgo.ApplicationCommandOption{
				{
					Type:        discordgo.ApplicationCommandOptionString,
					Name:        "query",
					Description: "The search query to remove",
					Required:    true,
				},
			},
		},
		{
			Name:        "listqueries",
			Description: "List all monitored queries for this server",
		},
		{
			Name:        "setrole",
			Description: "Set a role that can use the bot (admin only)",
			Options: []*discordgo.ApplicationCommandOption{
				{
					Type:        discordgo.ApplicationCommandOptionRole,
					Name:        "role",
					Description: "The role to allow",
					Required:    true,
				},
			},
		},
		{
			Name:        "removerole",
			Description: "Remove a role from allowed roles (admin only)",
			Options: []*discordgo.ApplicationCommandOption{
				{
					Type:        discordgo.ApplicationCommandOptionRole,
					Name:        "role",
					Description: "The role to remove",
					Required:    true,
				},
			},
		},
		{
			Name:        "search",
			Description: "Search YouTube and return results ordered by date",
			Options: []*discordgo.ApplicationCommandOption{
				{
					Type:        discordgo.ApplicationCommandOptionString,
					Name:        "query",
					Description: "The search query",
					Required:    true,
				},
				{
					Type:        discordgo.ApplicationCommandOptionInteger,
					Name:        "limit",
					Description: "Number of results (1-10)",
					Required:    false,
				},
			},
		},
	}

	for _, cmd := range commands {
		_, err := s.ApplicationCommandCreate(s.State.User.ID, "", cmd)
		if err != nil {
			log.Printf("Cannot create command %v: %v", cmd.Name, err)
		}
	}

	s.AddHandler(b.onInteractionCreate)
}

func (b *Bot) onMessageCreate(s *discordgo.Session, m *discordgo.MessageCreate) {
	if m.Author.Bot {
		return
	}

	if strings.HasPrefix(m.Content, "!yt ") {
		parts := strings.Fields(m.Content[4:])
		if len(parts) == 0 {
			return
		}

		command := parts[0]

		switch command {
		case "help":
			b.sendHelpMessage(s, m.ChannelID)
		}
	}
}

func (b *Bot) onInteractionCreate(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if i.ApplicationCommandData().Name == "" {
		return
	}

	if !b.hasPermission(s, i) {
		s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "❌ You don't have permission to use this bot. Contact an administrator.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		return
	}

	switch i.ApplicationCommandData().Name {
	case "addquery":
		b.handleAddQuery(s, i)
	case "removequery":
		b.handleRemoveQuery(s, i)
	case "listqueries":
		b.handleListQueries(s, i)
	case "setrole":
		b.handleSetRole(s, i)
	case "removerole":
		b.handleRemoveRole(s, i)
	case "search":
		b.handleSearch(s, i)
	}
}

func (b *Bot) hasPermission(s *discordgo.Session, i *discordgo.InteractionCreate) bool {
	member := i.Member
	if member == nil {
		return false
	}

	guildID := i.GuildID
	if guildID == "" {
		return false
	}

	perms, err := s.UserChannelPermissions(i.Member.User.ID, i.ChannelID)
	if err == nil && perms&discordgo.PermissionAdministrator != 0 {
		return true
	}

	b.rolesMu.RLock()
	guildRoles, exists := b.rolesCache[guildID]
	b.rolesMu.RUnlock()

	if !exists || len(guildRoles) == 0 {
		return true
	}

	for _, userRole := range member.Roles {
		if guildRoles[userRole] {
			return true
		}
	}

	return false
}

func (b *Bot) handleAddQuery(s *discordgo.Session, i *discordgo.InteractionCreate) {
	options := i.ApplicationCommandData().Options
	var queryText string
	var channelID string

	for _, opt := range options {
		switch opt.Name {
		case "query":
			queryText = opt.StringValue()
		case "channel":
			channelID = opt.ChannelValue(s).ID
		}
	}

	if queryText == "" || channelID == "" {
		s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "❌ Missing required parameters.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		return
	}

	err := b.db.AddQuery(queryText, i.GuildID, channelID)
	if err != nil {
		s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: fmt.Sprintf("❌ Failed to add query: %v", err),
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		return
	}

	if err := b.loadQueriesFromDB(); err != nil {
		log.Printf("Warning: Failed to reload queries after add: %v", err)
	}

	s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: fmt.Sprintf("✅ Added query: `%s` - Monitoring for new videos in <#%s>!", queryText, channelID),
			Flags:   discordgo.MessageFlagsEphemeral,
		},
	})
}

func (b *Bot) handleRemoveQuery(s *discordgo.Session, i *discordgo.InteractionCreate) {
	options := i.ApplicationCommandData().Options
	var queryText string

	for _, opt := range options {
		if opt.Name == "query" {
			queryText = opt.StringValue()
			break
		}
	}

	if queryText == "" {
		s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "❌ Missing query parameter.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		return
	}

	err := b.db.RemoveQuery(queryText, i.GuildID)
	if err != nil {
		s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: fmt.Sprintf("❌ Failed to remove query: %v", err),
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		return
	}

	b.queriesMu.Lock()
	if guildQueries, exists := b.queriesCache[i.GuildID]; exists {
		delete(guildQueries, queryText)
		if len(guildQueries) == 0 {
			delete(b.queriesCache, i.GuildID)
		}
	}
	b.queriesMu.Unlock()

	s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: fmt.Sprintf("✅ Removed query: `%s`", queryText),
			Flags:   discordgo.MessageFlagsEphemeral,
		},
	})
}

func (b *Bot) handleListQueries(s *discordgo.Session, i *discordgo.InteractionCreate) {
	b.queriesMu.RLock()
	guildQueries, exists := b.queriesCache[i.GuildID]
	b.queriesMu.RUnlock()

	if !exists || len(guildQueries) == 0 {
		s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "📋 No queries are currently being monitored.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		return
	}

	var builder strings.Builder
	builder.WriteString("📋 **Monitored Queries:**\n\n")
	for _, q := range guildQueries {
		builder.WriteString(fmt.Sprintf("• `%s`\n", q.QueryText))
		builder.WriteString(fmt.Sprintf("  Channel: <#%s>\n", q.ChannelID))
		if q.LastCheckedAt != nil {
			builder.WriteString(fmt.Sprintf("  Last checked: %s\n", q.LastCheckedAt.Format("2006-01-02 15:04:05")))
		}
		builder.WriteString("\n")
	}

	s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: builder.String(),
			Flags:   discordgo.MessageFlagsEphemeral,
		},
	})
}

func (b *Bot) handleSetRole(s *discordgo.Session, i *discordgo.InteractionCreate) {
	perms, err := s.UserChannelPermissions(i.Member.User.ID, i.ChannelID)
	if err != nil || perms&discordgo.PermissionAdministrator == 0 {
		s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "❌ Only administrators can set allowed roles.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		return
	}

	options := i.ApplicationCommandData().Options
	var roleID string

	for _, opt := range options {
		if opt.Name == "role" {
			roleID = opt.RoleValue(s, i.GuildID).ID
			break
		}
	}

	if roleID == "" {
		s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "❌ Missing role parameter.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		return
	}

	err = b.db.AddAllowedRole(i.GuildID, roleID)
	if err != nil {
		s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: fmt.Sprintf("❌ Failed to add role: %v", err),
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		return
	}

	b.rolesMu.Lock()
	if b.rolesCache[i.GuildID] == nil {
		b.rolesCache[i.GuildID] = make(map[string]bool)
	}
	b.rolesCache[i.GuildID][roleID] = true
	b.rolesMu.Unlock()

	s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: fmt.Sprintf("✅ Added role <@&%s> to allowed roles.", roleID),
			Flags:   discordgo.MessageFlagsEphemeral,
		},
	})
}

func (b *Bot) handleRemoveRole(s *discordgo.Session, i *discordgo.InteractionCreate) {
	perms, err := s.UserChannelPermissions(i.Member.User.ID, i.ChannelID)
	if err != nil || perms&discordgo.PermissionAdministrator == 0 {
		s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "❌ Only administrators can remove allowed roles.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		return
	}

	options := i.ApplicationCommandData().Options
	var roleID string

	for _, opt := range options {
		if opt.Name == "role" {
			roleID = opt.RoleValue(s, i.GuildID).ID
			break
		}
	}

	if roleID == "" {
		s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "❌ Missing role parameter.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		return
	}

	err = b.db.RemoveAllowedRole(i.GuildID, roleID)
	if err != nil {
		s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: fmt.Sprintf("❌ Failed to remove role: %v", err),
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		return
	}

	b.rolesMu.Lock()
	if guildRoles, exists := b.rolesCache[i.GuildID]; exists {
		delete(guildRoles, roleID)
		if len(guildRoles) == 0 {
			delete(b.rolesCache, i.GuildID)
		}
	}
	b.rolesMu.Unlock()

	s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: fmt.Sprintf("✅ Removed role <@&%s> from allowed roles.", roleID),
			Flags:   discordgo.MessageFlagsEphemeral,
		},
	})
}

func (b *Bot) handleSearch(s *discordgo.Session, i *discordgo.InteractionCreate) {
	options := i.ApplicationCommandData().Options
	var queryText string
	limit := 5

	for _, opt := range options {
		switch opt.Name {
		case "query":
			queryText = opt.StringValue()
		case "limit":
			limit = int(opt.IntValue())
			if limit < 1 || limit > 10 {
				limit = 5
			}
		}
	}

	if queryText == "" {
		s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "❌ Missing query parameter.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		return
	}

	s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: "🔍 Searching YouTube...",
			Flags:   discordgo.MessageFlagsEphemeral,
		},
	})

	videos, err := b.youtube.SearchVideos(queryText, limit)
	if err != nil {
		s.FollowupMessageCreate(i.Interaction, true, &discordgo.WebhookParams{
			Content: fmt.Sprintf("❌ Failed to search: %v", err),
		})
		return
	}

	if len(videos) == 0 {
		s.FollowupMessageCreate(i.Interaction, true, &discordgo.WebhookParams{
			Content: "❌ No videos found.",
		})
		return
	}

	var builder strings.Builder
	builder.WriteString(fmt.Sprintf("🔍 **Search results for `%s` (sorted by date):**\n\n", queryText))

	for idx, video := range videos {
		builder.WriteString(fmt.Sprintf("%d. **%s**\n", idx+1, video.Title))
		builder.WriteString(fmt.Sprintf("   👤 %s\n", video.ChannelName))
		builder.WriteString(fmt.Sprintf("   📅 %s\n", video.PublishedAt.Format("January 2, 2006")))
		builder.WriteString(fmt.Sprintf("   🔗 %s\n\n", video.URL))
	}

	content := builder.String()
	if len(content) > 2000 {
		content = content[:1997] + "..."
	}

	s.FollowupMessageCreate(i.Interaction, true, &discordgo.WebhookParams{
		Content: content,
	})
}

func (b *Bot) monitoringLoop() {
	ticker := time.NewTicker(b.checkInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			b.checkForNewVideos()
		case <-b.stopChan:
			return
		}
	}
}

func (b *Bot) checkForNewVideos() {
	b.queriesMu.RLock()
	allQueries := make([]*database.Query, 0)
	for _, guildQueries := range b.queriesCache {
		for _, query := range guildQueries {
			allQueries = append(allQueries, query)
		}
	}
	b.queriesMu.RUnlock()

	checkTime := time.Now()

	for _, query := range allQueries {
		videos, err := b.youtube.SearchVideos(query.QueryText, 10)
		if err != nil {
			log.Printf("Error searching for query '%s': %v", query.QueryText, err)
			continue
		}

		if len(videos) == 0 {
			continue
		}

		var cutoffTime time.Time
		if query.LastCheckedAt != nil {
			cutoffTime = *query.LastCheckedAt
		}

		var newVideos []youtube.Video
		for _, video := range videos {
			if query.LastVideoID != "" && video.ID == query.LastVideoID {
				continue
			}

			if query.LastCheckedAt == nil || video.PublishedAt.After(cutoffTime) {
				newVideos = append(newVideos, video)
			}
		}

		for i := len(newVideos) - 1; i >= 0; i-- {
			video := newVideos[i]
			err = b.sendVideoNotification(query.ChannelID, &video, query.QueryText)
			if err != nil {
				log.Printf("Error sending notification for query '%s': %v", query.QueryText, err)
				continue
			}
			log.Printf("Sent notification for new video: %s (query: %s, published: %s)", video.Title, query.QueryText, video.PublishedAt.Format("2006-01-02 15:04:05"))
		}

		if len(videos) > 0 {
			latestVideoID := videos[0].ID
			err = b.db.UpdateQueryLastChecked(query.ID, latestVideoID, checkTime)
			if err != nil {
				log.Printf("Error updating query '%s': %v", query.QueryText, err)
			} else {
				b.queriesMu.Lock()
				if guildQueries, exists := b.queriesCache[query.GuildID]; exists {
					if q, exists := guildQueries[query.QueryText]; exists {
						lastChecked := checkTime
						q.LastCheckedAt = &lastChecked
						q.LastVideoID = latestVideoID
					}
				}
				b.queriesMu.Unlock()
			}
		}
	}
}

func (b *Bot) loadQueriesFromDB() error {
	queries, err := b.db.GetAllQueries()
	if err != nil {
		return err
	}

	b.queriesMu.Lock()
	defer b.queriesMu.Unlock()

	b.queriesCache = make(map[string]map[string]*database.Query)
	for i := range queries {
		q := &queries[i]
		if b.queriesCache[q.GuildID] == nil {
			b.queriesCache[q.GuildID] = make(map[string]*database.Query)
		}
		b.queriesCache[q.GuildID][q.QueryText] = q
	}

	return nil
}

func (b *Bot) loadRolesFromDB() error {
	allQueries, err := b.db.GetAllQueries()
	if err != nil {
		return err
	}

	guildIDs := make(map[string]bool)
	for _, q := range allQueries {
		guildIDs[q.GuildID] = true
	}

	b.rolesMu.Lock()
	defer b.rolesMu.Unlock()

	b.rolesCache = make(map[string]map[string]bool)
	for guildID := range guildIDs {
		roles, err := b.db.GetAllowedRoles(guildID)
		if err != nil {
			log.Printf("Error loading roles for guild %s: %v", guildID, err)
			continue
		}
		if len(roles) > 0 {
			b.rolesCache[guildID] = make(map[string]bool)
			for _, role := range roles {
				b.rolesCache[guildID][role.RoleID] = true
			}
		}
	}

	return nil
}

func (b *Bot) sendVideoNotification(channelID string, video *youtube.Video, queryText string) error {
	description := video.Description
	if len(description) > 1000 {
		description = description[:1000] + "..."
	}

	embed := &discordgo.MessageEmbed{
		Title:       video.Title,
		Description: description,
		URL:         video.URL,
		Color:       0xFF0000,
		Thumbnail: &discordgo.MessageEmbedThumbnail{
			URL: video.Thumbnail,
		},
		Fields: []*discordgo.MessageEmbedField{
			{
				Name:   "Channel",
				Value:  video.ChannelName,
				Inline: true,
			},
			{
				Name:   "Published",
				Value:  formatTime(video.PublishedAt),
				Inline: true,
			},
			{
				Name:   "Query",
				Value:  queryText,
				Inline: false,
			},
		},
		Timestamp: video.PublishedAt.Format(time.RFC3339),
		Footer: &discordgo.MessageEmbedFooter{
			Text: "YouTube Monitor",
		},
	}

	_, err := b.session.ChannelMessageSendEmbed(channelID, embed)
	return err
}

func formatTime(t time.Time) string {
	now := time.Now()
	diff := now.Sub(t)

	if diff < time.Minute {
		return "Just now"
	} else if diff < time.Hour {
		minutes := int(diff.Minutes())
		return fmt.Sprintf("%d minute%s ago", minutes, pluralize(minutes))
	} else if diff < 24*time.Hour {
		hours := int(diff.Hours())
		return fmt.Sprintf("%d hour%s ago", hours, pluralize(hours))
	} else if diff < 7*24*time.Hour {
		days := int(diff.Hours() / 24)
		return fmt.Sprintf("%d day%s ago", days, pluralize(days))
	} else {
		return t.Format("January 2, 2006")
	}
}

func pluralize(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func (b *Bot) sendHelpMessage(s *discordgo.Session, channelID string) {
	helpText := "**YouTube Monitor Bot Commands:**\n\n" +
		"`/addquery` - Add a new YouTube search query to monitor\n" +
		"`/removequery` - Remove a monitored query\n" +
		"`/listqueries` - List all monitored queries\n" +
		"`/search` - Search YouTube and return results ordered by date\n" +
		"`/setrole` - Set a role that can use the bot (admin only)\n" +
		"`/removerole` - Remove a role from allowed roles (admin only)\n\n" +
		"**Note:** Use slash commands (/) for all interactions."

	s.ChannelMessageSend(channelID, helpText)
}
