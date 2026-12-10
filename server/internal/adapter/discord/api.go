package discord

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"time"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/service/backup"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/service/guilds"
)

// Compile-time checks that the client fits the ports it serves.
var (
	_ guilds.Discord = (*Client)(nil)
	_ backup.Discord = (*Client)(nil)
)

// flagSuppressNotifications keeps chunk uploads from pinging anyone.
const flagSuppressNotifications = 1 << 12

type apiUser struct {
	ID string `json:"id"`
}

type apiGuild struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Icon string `json:"icon"`
}

type apiChannel struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Type     int    `json:"type"`
	ParentID string `json:"parent_id"`
}

type apiAttachment struct {
	ID       string `json:"id"`
	Filename string `json:"filename"`
	Size     int64  `json:"size"`
	URL      string `json:"url"`
}

type apiMessage struct {
	ID          string          `json:"id"`
	ChannelID   string          `json:"channel_id"`
	Content     string          `json:"content"`
	Attachments []apiAttachment `json:"attachments"`
}

// BotUser returns the bot's own user ID (cached after the first call).
func (c *Client) BotUser(ctx context.Context) (domain.UserID, error) {
	c.botOnce.Do(func() {
		var u apiUser
		c.botErr = c.getJSON(ctx, "/users/@me", &u)
		c.botID = domain.UserID(u.ID)
	})
	return c.botID, c.botErr
}

// BotGuilds lists the guilds the bot is in (first 200).
func (c *Client) BotGuilds(ctx context.Context) ([]domain.GuildID, error) {
	var gs []apiGuild
	if err := c.getJSON(ctx, "/users/@me/guilds?limit=200", &gs); err != nil {
		return nil, err
	}
	out := make([]domain.GuildID, len(gs))
	for i, g := range gs {
		out[i] = domain.GuildID(g.ID)
	}
	return out, nil
}

// Guild returns ErrNotFound when the bot is not in the guild.
func (c *Client) Guild(ctx context.Context, id domain.GuildID) (guilds.GuildInfo, error) {
	var g apiGuild
	if err := c.getJSON(ctx, "/guilds/"+string(id), &g); err != nil {
		if errors.Is(err, domain.ErrForbidden) {
			return guilds.GuildInfo{}, fmt.Errorf("bot is not in guild %s: %w", id, domain.ErrNotFound)
		}
		return guilds.GuildInfo{}, err
	}
	return guilds.GuildInfo{ID: domain.GuildID(g.ID), Name: g.Name, IconURL: GuildIconURL(g.ID, g.Icon)}, nil
}

// GuildIconURL builds a CDN URL for a guild icon hash ("" if none).
func GuildIconURL(guildID, icon string) string {
	if icon == "" {
		return ""
	}
	return "https://cdn.discordapp.com/icons/" + guildID + "/" + icon + ".png"
}

// GuildChannels lists a guild's channels.
func (c *Client) GuildChannels(ctx context.Context, id domain.GuildID) ([]guilds.ChannelInfo, error) {
	var chs []apiChannel
	if err := c.getJSON(ctx, "/guilds/"+string(id)+"/channels", &chs); err != nil {
		return nil, err
	}
	out := make([]guilds.ChannelInfo, len(chs))
	for i, ch := range chs {
		out[i] = guilds.ChannelInfo{ID: domain.ChannelID(ch.ID), Name: ch.Name, Type: ch.Type, ParentID: domain.ChannelID(ch.ParentID)}
	}
	return out, nil
}

// ChannelByName finds a channel by exact name.
func (c *Client) ChannelByName(ctx context.Context, guild domain.GuildID, name string) (domain.ChannelID, error) {
	chs, err := c.GuildChannels(ctx, guild)
	if err != nil {
		return "", err
	}
	for _, ch := range chs {
		if ch.Name == name {
			return ch.ID, nil
		}
	}
	return "", fmt.Errorf("channel %q in guild %s: %w", name, guild, domain.ErrNotFound)
}

// CreateChannel creates a channel or category.
func (c *Client) CreateChannel(ctx context.Context, guild domain.GuildID, spec guilds.ChannelSpec) (guilds.ChannelInfo, error) {
	type overwrite struct {
		ID    string `json:"id"`
		Type  int    `json:"type"`
		Allow string `json:"allow"`
		Deny  string `json:"deny"`
	}
	body := struct {
		Name       string      `json:"name"`
		Type       int         `json:"type"`
		ParentID   string      `json:"parent_id,omitempty"`
		Topic      string      `json:"topic,omitempty"`
		Overwrites []overwrite `json:"permission_overwrites,omitempty"`
	}{Name: spec.Name, Type: spec.Type, ParentID: string(spec.ParentID), Topic: spec.Topic}
	for _, o := range spec.Overwrites {
		body.Overwrites = append(body.Overwrites, overwrite{
			ID: o.ID, Type: o.Type, Allow: strconv.FormatUint(o.Allow, 10), Deny: strconv.FormatUint(o.Deny, 10),
		})
	}
	var ch apiChannel
	if err := c.sendJSON(ctx, http.MethodPost, "/guilds/"+string(guild)+"/channels", body, &ch, "Shardbox storage setup"); err != nil {
		return guilds.ChannelInfo{}, err
	}
	return guilds.ChannelInfo{ID: domain.ChannelID(ch.ID), Name: ch.Name, Type: ch.Type, ParentID: domain.ChannelID(ch.ParentID)}, nil
}

// Put uploads data as a message attachment and returns the message ID.
func (c *Client) Put(ctx context.Context, channel domain.ChannelID, filename string, data []byte) (domain.MessageID, error) {
	return c.PostFile(ctx, channel, "", filename, data)
}

// PostFile posts a message with one attachment.
func (c *Client) PostFile(ctx context.Context, channel domain.ChannelID, content, filename string, data []byte) (domain.MessageID, error) {
	body, ctype, err := multipartMessage(content, filename, data)
	if err != nil {
		return "", err
	}
	var m apiMessage
	if err := c.do(ctx, request{method: http.MethodPost, path: "/channels/" + string(channel) + "/messages", body: body, contentType: ctype}, &m); err != nil {
		return "", err
	}
	if len(m.Attachments) > 0 {
		c.cacheURL(domain.MessageID(m.ID), m.Attachments[0].URL)
	}
	return domain.MessageID(m.ID), nil
}

// Post posts a text message.
func (c *Client) Post(ctx context.Context, channel domain.ChannelID, content string) (domain.MessageID, error) {
	var m apiMessage
	in := map[string]any{"content": content, "flags": flagSuppressNotifications, "allowed_mentions": map[string]any{"parse": []string{}}}
	if err := c.sendJSON(ctx, http.MethodPost, "/channels/"+string(channel)+"/messages", in, &m, ""); err != nil {
		return "", err
	}
	return domain.MessageID(m.ID), nil
}

func multipartMessage(content, filename string, data []byte) ([]byte, string, error) {
	var buf bytes.Buffer
	buf.Grow(len(data) + 1024)
	w := multipart.NewWriter(&buf)
	payload, err := json.Marshal(map[string]any{
		"content":          content,
		"flags":            flagSuppressNotifications,
		"allowed_mentions": map[string]any{"parse": []string{}},
		"attachments":      []map[string]any{{"id": 0, "filename": filename}},
	})
	if err != nil {
		return nil, "", err
	}
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", `form-data; name="payload_json"`)
	h.Set("Content-Type", "application/json")
	pw, err := w.CreatePart(h)
	if err != nil {
		return nil, "", err
	}
	if _, err := pw.Write(payload); err != nil {
		return nil, "", err
	}
	fh := textproto.MIMEHeader{}
	fh.Set("Content-Disposition", fmt.Sprintf(`form-data; name="files[0]"; filename=%q`, filename))
	fh.Set("Content-Type", "application/octet-stream")
	fw, err := w.CreatePart(fh)
	if err != nil {
		return nil, "", err
	}
	if _, err := fw.Write(data); err != nil {
		return nil, "", err
	}
	if err := w.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), w.FormDataContentType(), nil
}

func (c *Client) message(ctx context.Context, channel domain.ChannelID, id domain.MessageID) (apiMessage, error) {
	var m apiMessage
	err := c.getJSON(ctx, "/channels/"+string(channel)+"/messages/"+string(id), &m)
	return m, err
}

// Message loads a message's text.
func (c *Client) Message(ctx context.Context, channel domain.ChannelID, id domain.MessageID) (backup.Message, error) {
	m, err := c.message(ctx, channel, id)
	return backup.Message{ID: domain.MessageID(m.ID), Content: m.Content}, err
}

// Recent lists up to limit (max 100) of the newest messages, newest first.
func (c *Client) Recent(ctx context.Context, channel domain.ChannelID, limit int) ([]backup.Message, error) {
	var ms []apiMessage
	if err := c.getJSON(ctx, "/channels/"+string(channel)+"/messages?limit="+strconv.Itoa(min(max(limit, 1), 100)), &ms); err != nil {
		return nil, err
	}
	out := make([]backup.Message, len(ms))
	for i, m := range ms {
		out[i] = backup.Message{ID: domain.MessageID(m.ID), Content: m.Content}
	}
	return out, nil
}

// Exists reports whether a chunk message is still there.
func (c *Client) Exists(ctx context.Context, ref domain.ChunkRef) (bool, error) {
	m, err := c.message(ctx, ref.ChannelID, ref.MessageID)
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return false, nil
	case err != nil:
		return false, err
	}
	return len(m.Attachments) > 0, nil
}

// Get downloads a message's first attachment. Signed CDN URLs expire, so a
// cached URL is used until its expiry and refreshed by re-fetching the
// message (the documented way to get a fresh one).
func (c *Client) Get(ctx context.Context, ref domain.ChunkRef) ([]byte, error) {
	if u, ok := c.urls.get(ref.MessageID, c.now()); ok {
		data, err := c.fetchCDN(ctx, u)
		if err == nil {
			return data, nil
		}
		if !errors.Is(err, errExpired) {
			return nil, err
		}
		c.urls.drop(ref.MessageID)
	}
	m, err := c.message(ctx, ref.ChannelID, ref.MessageID)
	if err != nil {
		return nil, err
	}
	if len(m.Attachments) == 0 {
		return nil, fmt.Errorf("message %s has no attachment: %w", ref.MessageID, domain.ErrNotFound)
	}
	u := m.Attachments[0].URL
	c.cacheURL(ref.MessageID, u)
	data, err := c.fetchCDN(ctx, u)
	if errors.Is(err, errExpired) {
		return nil, fmt.Errorf("fresh attachment url rejected: %w", domain.ErrUpstream)
	}
	return data, err
}

func (c *Client) cacheURL(id domain.MessageID, raw string) {
	if exp, ok := urlExpiry(raw); ok {
		// Stop using a URL a minute before Discord does.
		c.urls.put(id, raw, exp.Add(-time.Minute))
	}
}

// urlExpiry reads the hex Unix time in a signed URL's ex parameter.
func urlExpiry(raw string) (time.Time, bool) {
	u, err := url.Parse(raw)
	if err != nil {
		return time.Time{}, false
	}
	sec, err := strconv.ParseInt(u.Query().Get("ex"), 16, 64)
	if err != nil {
		return time.Time{}, false
	}
	return time.Unix(sec, 0), true
}

func (c *Client) fetchCDN(ctx context.Context, raw string) ([]byte, error) {
	for attempt := range 3 {
		if attempt > 0 {
			if err := sleep(ctx, time.Duration(attempt)*500*time.Millisecond); err != nil {
				return nil, err
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", userAgent)
		resp, err := c.hc.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			continue
		}
		switch resp.StatusCode {
		case http.StatusOK:
			data, err := io.ReadAll(io.LimitReader(resp.Body, maxAttachment+1))
			_ = resp.Body.Close()
			if err != nil {
				continue
			}
			if len(data) > maxAttachment {
				return nil, fmt.Errorf("attachment larger than %d bytes: %w", maxAttachment, domain.ErrUpstream)
			}
			return data, nil
		case http.StatusForbidden, http.StatusNotFound:
			_ = resp.Body.Close()
			return nil, errExpired
		default:
			_ = resp.Body.Close()
		}
	}
	return nil, fmt.Errorf("cdn download failed: %w", domain.ErrUpstream)
}

// discordEpoch is the start of Discord snowflake time.
const discordEpoch = 1420070400000

// bulkDeleteMaxAge is how old messages may be for bulk delete (14 days,
// minus a margin).
const bulkDeleteMaxAge = 14*24*time.Hour - time.Hour

func snowflakeTime(id domain.MessageID) (time.Time, bool) {
	v, err := strconv.ParseUint(string(id), 10, 64)
	if err != nil {
		return time.Time{}, false
	}
	return time.UnixMilli(int64(v>>22) + discordEpoch), true
}

// DeleteMessages deletes messages in one channel: bulk delete for recent
// ones, one by one for the rest. Messages already gone count as deleted.
func (c *Client) DeleteMessages(ctx context.Context, channel domain.ChannelID, ids []domain.MessageID) error {
	var recent, old []domain.MessageID
	cutoff := c.now().Add(-bulkDeleteMaxAge)
	for _, id := range ids {
		if t, ok := snowflakeTime(id); ok && t.After(cutoff) {
			recent = append(recent, id)
		} else {
			old = append(old, id)
		}
	}
	for len(recent) >= 2 {
		n := min(len(recent), 100)
		body := map[string]any{"messages": recent[:n]}
		err := c.sendJSON(ctx, http.MethodPost, "/channels/"+string(channel)+"/messages/bulk-delete", body, nil, "Shardbox cleanup")
		var apiErr *APIError
		switch {
		case errors.As(err, &apiErr) && apiErr.Status < 500 && apiErr.Status != http.StatusTooManyRequests:
			// Some message was unknown or too old: delete this batch one by one.
			old = append(old, recent[:n]...)
		case err != nil:
			return err
		}
		recent = recent[n:]
	}
	for _, id := range append(old, recent...) {
		err := c.do(ctx, request{method: http.MethodDelete, path: "/channels/" + string(channel) + "/messages/" + string(id), reason: "Shardbox cleanup"}, nil)
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return err
		}
		c.urls.drop(id)
	}
	return nil
}
