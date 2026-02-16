package database

import (
	"database/sql"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

type DB struct {
	conn *sql.DB
}

type Query struct {
	ID            int
	QueryText     string
	GuildID       string
	ChannelID     string
	CreatedAt     time.Time
	LastCheckedAt *time.Time
	LastVideoID   string
}

type AllowedRole struct {
	ID      int
	GuildID string
	RoleID  string
}

func NewDB(dbPath string) (*DB, error) {
	conn, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}

	if err := conn.Ping(); err != nil {
		return nil, fmt.Errorf("failed to ping database: %w", err)
	}

	if err := initSchema(conn); err != nil {
		return nil, fmt.Errorf("failed to initialize schema: %w", err)
	}

	return &DB{conn: conn}, nil
}

func initSchema(conn *sql.DB) error {
	schema := `
	CREATE TABLE IF NOT EXISTS queries (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		query_text TEXT NOT NULL,
		guild_id TEXT NOT NULL,
		channel_id TEXT NOT NULL,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		last_checked_at DATETIME,
		last_video_id TEXT,
		UNIQUE(query_text, guild_id)
	);

	CREATE TABLE IF NOT EXISTS allowed_roles (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		guild_id TEXT NOT NULL,
		role_id TEXT NOT NULL,
		UNIQUE(guild_id, role_id)
	);

	CREATE INDEX IF NOT EXISTS idx_queries_guild ON queries(guild_id);
	CREATE INDEX IF NOT EXISTS idx_queries_last_checked ON queries(last_checked_at);
	CREATE INDEX IF NOT EXISTS idx_allowed_roles_guild ON allowed_roles(guild_id);
	`

	_, err := conn.Exec(schema)
	return err
}

func (db *DB) Close() error {
	return db.conn.Close()
}

func (db *DB) AddQuery(queryText, guildID, channelID string) error {
	_, err := db.conn.Exec(
		"INSERT INTO queries (query_text, guild_id, channel_id) VALUES (?, ?, ?)",
		queryText, guildID, channelID,
	)
	return err
}

func (db *DB) RemoveQuery(queryText, guildID string) error {
	_, err := db.conn.Exec(
		"DELETE FROM queries WHERE query_text = ? AND guild_id = ?",
		queryText, guildID,
	)
	return err
}

func (db *DB) GetQueries(guildID string) ([]Query, error) {
	rows, err := db.conn.Query(
		"SELECT id, query_text, guild_id, channel_id, created_at, last_checked_at, last_video_id FROM queries WHERE guild_id = ?",
		guildID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var queries []Query
	for rows.Next() {
		var q Query
		var createdAt, lastCheckedAt, lastVideoID sql.NullString
		err := rows.Scan(
			&q.ID, &q.QueryText, &q.GuildID, &q.ChannelID,
			&createdAt, &lastCheckedAt, &lastVideoID,
		)
		if err != nil {
			return nil, err
		}

		if createdAt.Valid {
			if t, err := time.Parse("2006-01-02 15:04:05", createdAt.String); err == nil {
				q.CreatedAt = t
			}
		}
		if lastCheckedAt.Valid {
			if t, err := time.Parse("2006-01-02 15:04:05", lastCheckedAt.String); err == nil {
				q.LastCheckedAt = &t
			}
		}
		if lastVideoID.Valid {
			q.LastVideoID = lastVideoID.String
		}

		queries = append(queries, q)
	}

	return queries, rows.Err()
}

func (db *DB) GetAllQueries() ([]Query, error) {
	rows, err := db.conn.Query(
		"SELECT id, query_text, guild_id, channel_id, created_at, last_checked_at, last_video_id FROM queries",
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var queries []Query
	for rows.Next() {
		var q Query
		var createdAt, lastCheckedAt, lastVideoID sql.NullString
		err := rows.Scan(
			&q.ID, &q.QueryText, &q.GuildID, &q.ChannelID,
			&createdAt, &lastCheckedAt, &lastVideoID,
		)
		if err != nil {
			return nil, err
		}

		if createdAt.Valid {
			if t, err := time.Parse("2006-01-02 15:04:05", createdAt.String); err == nil {
				q.CreatedAt = t
			}
		}
		if lastCheckedAt.Valid {
			if t, err := time.Parse("2006-01-02 15:04:05", lastCheckedAt.String); err == nil {
				q.LastCheckedAt = &t
			}
		}
		if lastVideoID.Valid {
			q.LastVideoID = lastVideoID.String
		}

		queries = append(queries, q)
	}

	return queries, rows.Err()
}

func (db *DB) UpdateQueryLastChecked(queryID int, videoID string, checkTime time.Time) error {
	_, err := db.conn.Exec(
		"UPDATE queries SET last_checked_at = ?, last_video_id = ? WHERE id = ?",
		checkTime.Format("2006-01-02 15:04:05"), videoID, queryID,
	)
	return err
}

func (db *DB) AddAllowedRole(guildID, roleID string) error {
	_, err := db.conn.Exec(
		"INSERT OR IGNORE INTO allowed_roles (guild_id, role_id) VALUES (?, ?)",
		guildID, roleID,
	)
	return err
}

func (db *DB) RemoveAllowedRole(guildID, roleID string) error {
	_, err := db.conn.Exec(
		"DELETE FROM allowed_roles WHERE guild_id = ? AND role_id = ?",
		guildID, roleID,
	)
	return err
}

func (db *DB) GetAllowedRoles(guildID string) ([]AllowedRole, error) {
	rows, err := db.conn.Query(
		"SELECT id, guild_id, role_id FROM allowed_roles WHERE guild_id = ?",
		guildID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var roles []AllowedRole
	for rows.Next() {
		var r AllowedRole
		err := rows.Scan(&r.ID, &r.GuildID, &r.RoleID)
		if err != nil {
			return nil, err
		}
		roles = append(roles, r)
	}

	return roles, rows.Err()
}

func (db *DB) IsRoleAllowed(guildID, roleID string) (bool, error) {
	var count int
	err := db.conn.QueryRow(
		"SELECT COUNT(*) FROM allowed_roles WHERE guild_id = ? AND role_id = ?",
		guildID, roleID,
	).Scan(&count)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}
