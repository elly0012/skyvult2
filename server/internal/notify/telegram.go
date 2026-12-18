package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// ── Telegram (team alerts) ───────────────────────────────────────────────
// POST https://api.telegram.org/bot<token>/sendMessage. The token is in the URL, so errors never
// carry the URL (scrubErr). Plain text: nothing to escape. About 1 message a second per chat.

type TelegramConfig struct {
	Token   string // TELEGRAM_BOT_TOKEN, from @BotFather
	ChatID  string // TELEGRAM_CHAT_ID: you, or a group the bot is in
	BaseURL string // default https://api.telegram.org
	Client  *http.Client
}

func SendTelegram(ctx context.Context, cfg TelegramConfig, text string) error {
	if len([]rune(text)) > 4000 { // Telegram's limit is 4096
		text = string([]rune(text)[:4000]) + "…"
	}
	raw, _ := json.Marshal(map[string]any{"chat_id": cfg.ChatID, "text": text, "disable_web_page_preview": true})
	base := cfg.BaseURL
	if base == "" {
		base = "https://api.telegram.org"
	}
	req, err := http.NewRequestWithContext(ctx, "POST", base+"/bot"+cfg.Token+"/sendMessage", bytes.NewReader(raw))
	if err != nil {
		return &ProviderError{Message: "Telegram: bad request"}
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := client(cfg.Client).Do(req)
	if err != nil {
		return &ProviderError{Message: "Telegram: " + scrubErr(err), Retryable: true}
	}
	defer res.Body.Close()
	var out struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
		Parameters  struct {
			RetryAfter int `json:"retry_after"`
		} `json:"parameters"`
	}
	json.NewDecoder(res.Body).Decode(&out)
	if res.StatusCode == 200 && out.OK {
		return nil
	}
	msg := out.Description
	if msg == "" {
		msg = "request failed"
	}
	return &ProviderError{
		Message:    fmt.Sprintf("Telegram %d: %s", res.StatusCode, msg),
		Status:     res.StatusCode,
		Retryable:  res.StatusCode == 429 || res.StatusCode >= 500,
		RetryAfter: time.Duration(out.Parameters.RetryAfter) * time.Second,
	}
}
