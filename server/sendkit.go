package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/flarco/g"
	"github.com/pocketbase/pocketbase/tools/mailer"
)

const sendkitAPIURL = "https://api.sendkit.dev/emails"

type sendkitPayload struct {
	From    string `json:"from"`
	To      string `json:"to"`
	Subject string `json:"subject"`
	HTML    string `json:"html"`
	Text    string `json:"text,omitempty"`
}

func sendkitConfigured() bool {
	return strings.TrimSpace(os.Getenv("SENDKIT_API_KEY")) != ""
}

func sendkitFromAddress() string {
	if v := strings.TrimSpace(os.Getenv("SENDKIT_FROM")); v != "" {
		return v
	}
	return "SuaObra <contato@suaobra.com.br>"
}

func sendkitRecipient(message *mailer.Message) (string, error) {
	if message == nil || len(message.To) == 0 {
		return "", g.Error("destinatário de e-mail ausente")
	}
	addr := strings.TrimSpace(message.To[0].Address)
	if addr == "" {
		return "", g.Error("destinatário de e-mail inválido")
	}
	return addr, nil
}

func sendViaSendkit(message *mailer.Message) error {
	apiKey := strings.TrimSpace(os.Getenv("SENDKIT_API_KEY"))
	if apiKey == "" {
		return g.Error("SENDKIT_API_KEY não configurada")
	}

	to, err := sendkitRecipient(message)
	if err != nil {
		return err
	}

	html := strings.TrimSpace(message.HTML)
	if html == "" {
		html = strings.TrimSpace(message.Text)
	}
	if html == "" {
		return g.Error("corpo do e-mail vazio")
	}

	payload := sendkitPayload{
		From:    sendkitFromAddress(),
		To:      to,
		Subject: strings.TrimSpace(message.Subject),
		HTML:    html,
	}
	if text := strings.TrimSpace(message.Text); text != "" && text != html {
		payload.Text = text
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return g.Error(err, "erro ao montar payload Sendkit")
	}

	req, err := http.NewRequest(http.MethodPost, sendkitAPIURL, bytes.NewReader(body))
	if err != nil {
		return g.Error(err, "erro ao criar request Sendkit")
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return g.Error(err, "erro ao chamar Sendkit")
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(respBody))
		if msg == "" {
			msg = fmt.Sprintf("status %d", resp.StatusCode)
		}
		return g.Error("Sendkit recusou o envio: %s", msg)
	}

	return nil
}
