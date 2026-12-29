// Package bot answers /build in Discord with planner files.
package bot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"runtime/debug"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bwmarrin/discordgo"

	"github.com/aharrisaz/exile_builder/internal/convert"
	"github.com/aharrisaz/exile_builder/internal/pack"
	"github.com/aharrisaz/exile_builder/internal/planner"
	"github.com/aharrisaz/exile_builder/internal/source"
)

const (
	maxWaiting       = 5  // builds in progress or queued; more are turned away
	filesPerMessage  = 10 // Discord's limit
	maxAttachment    = 4 << 20
	whereToPut       = "Put %s in `Documents\\My Games\\Path of Exile 2\\BuildPlanner`, then open the build planner in the game."
	invitePermission = discordgo.PermissionViewChannel | discordgo.PermissionSendMessages | discordgo.PermissionEmbedLinks | discordgo.PermissionAttachFiles
)

type Bot struct {
	Store   *pack.Store
	Fetcher *source.Fetcher
	Client  *http.Client // downloads attached files

	waiting chan struct{}
	turn    chan struct{}
}

var command = &discordgo.ApplicationCommand{
	Name:             "build",
	Description:      "Turn a Path of Building 2 build into files for the in-game build planner",
	Contexts:         &[]discordgo.InteractionContextType{discordgo.InteractionContextGuild},
	IntegrationTypes: &[]discordgo.ApplicationIntegrationType{discordgo.ApplicationIntegrationGuildInstall},
	Options: []*discordgo.ApplicationCommandOption{
		{Type: discordgo.ApplicationCommandOptionString, Name: "link", Description: "A pobb.in link"},
		{Type: discordgo.ApplicationCommandOptionAttachment, Name: "file", Description: "Or a text file with a Path of Building code in it"},
		{Type: discordgo.ApplicationCommandOptionString, Name: "name", Description: "What to call the build in the planner", MaxLength: 80},
	},
}

// Start connects s and registers /build. It returns the link that adds the bot to a server.
func (b *Bot) Start(s *discordgo.Session) (invite string, err error) {
	b.waiting = make(chan struct{}, maxWaiting)
	b.turn = make(chan struct{}, 1)
	s.Identify.Intents = discordgo.IntentsNone // slash commands arrive without any
	app := make(chan string, 1)
	s.AddHandlerOnce(func(_ *discordgo.Session, r *discordgo.Ready) { app <- r.Application.ID })
	s.AddHandler(b.onInteraction)
	if err := s.Open(); err != nil {
		return "", err
	}
	select {
	case id := <-app:
		if _, err := s.ApplicationCommandBulkOverwrite(id, "", []*discordgo.ApplicationCommand{command}); err != nil {
			s.Close()
			return "", fmt.Errorf("couldn't register /build: %w", err)
		}
		return fmt.Sprintf("https://discord.com/oauth2/authorize?client_id=%s&scope=bot+applications.commands&permissions=%d", id, invitePermission), nil
	case <-time.After(30 * time.Second):
		s.Close()
		return "", errors.New("Discord didn't finish connecting")
	}
}

func (b *Bot) onInteraction(s *discordgo.Session, i *discordgo.InteractionCreate) {
	defer func() {
		if p := recover(); p != nil {
			log.Printf("panic: %v\n%s", p, debug.Stack())
		}
	}()
	if i.Type != discordgo.InteractionApplicationCommand || i.GuildID == "" || i.ApplicationCommandData().Name != "build" {
		return
	}
	// Discord wants an answer within 3 seconds, so say "thinking" first.
	if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseDeferredChannelMessageWithSource}); err != nil {
		log.Print("answer: ", err)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute) // replies stop working after 15
	defer cancel()
	messages, err := b.answer(ctx, i.ApplicationCommandData())
	if err != nil {
		text := clip(err.Error(), 1900)
		messages = []*discordgo.WebhookParams{{Content: text, Embeds: []*discordgo.MessageEmbed{}}}
	}
	// Build names come from strangers' links; they must never ping anyone.
	quiet := &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}}
	for n, m := range messages {
		if n == 0 {
			_, err = s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{Content: &m.Content, Embeds: &m.Embeds, Files: m.Files, AllowedMentions: quiet})
		} else {
			m.AllowedMentions = quiet
			_, err = s.FollowupMessageCreate(i.Interaction, true, m)
		}
		if err != nil {
			log.Print("reply: ", err)
			text := "Couldn't send the files here. Check that the bot may attach files in this channel."
			s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{Content: &text, Embeds: &[]*discordgo.MessageEmbed{}})
			return
		}
	}
}

func (b *Bot) answer(ctx context.Context, data discordgo.ApplicationCommandInteractionData) ([]*discordgo.WebhookParams, error) {
	var link, name string
	var file *discordgo.MessageAttachment
	for _, o := range data.Options {
		switch o.Name {
		case "link":
			link = strings.TrimSpace(o.StringValue())
		case "name":
			name = strings.TrimSpace(o.StringValue())
		case "file":
			if id, ok := o.Value.(string); ok && data.Resolved != nil {
				file = data.Resolved.Attachments[id]
			}
		}
	}
	if (link == "") == (file == nil) {
		return nil, errors.New("Give me one of these: a pobb.in `link`, or a text `file` with a Path of Building code in it.")
	}

	select {
	case b.waiting <- struct{}{}:
		defer func() { <-b.waiting }()
	default:
		return nil, errors.New("Too many builds at once. Try again in a minute.")
	}

	input := link
	if file != nil {
		var err error
		if input, err = b.download(ctx, file); err != nil {
			return nil, err
		}
	}
	xml, from, err := b.Fetcher.Resolve(ctx, input)
	if err != nil {
		return nil, err
	}
	select { // one conversion at a time keeps this PC usable
	case b.turn <- struct{}{}:
		defer func() { <-b.turn }()
	case <-ctx.Done():
		return nil, errors.New("Too many builds at once. Try again in a minute.")
	}
	dir, _, err := b.Store.Current()
	if err != nil {
		log.Print("engine: ", err)
		return nil, errors.New("The bot's game data isn't working. Ask whoever runs it to check.")
	}
	res, err := convert.Run(ctx, dir, xml)
	if err != nil {
		log.Print("convert: ", err)
		return nil, err
	}
	if name == "" {
		name = res.SuggestedName()
	}
	return reply(res, name, from)
}

func (b *Bot) download(ctx context.Context, a *discordgo.MessageAttachment) (string, error) {
	if a.Size > maxAttachment {
		return "", errors.New("That file is too big to be a Path of Building code.")
	}
	failed := errors.New("Couldn't read that file. Try again.")
	u, err := url.Parse(a.URL)
	if err != nil || u.Scheme != "https" || u.Hostname() != "cdn.discordapp.com" && u.Hostname() != "media.discordapp.net" {
		return "", failed
	}
	req, err := http.NewRequestWithContext(ctx, "GET", a.URL, nil)
	if err != nil {
		return "", failed
	}
	resp, err := b.Client.Do(req)
	if err != nil {
		return "", failed
	}
	defer resp.Body.Close()
	text, err := io.ReadAll(io.LimitReader(resp.Body, maxAttachment))
	if err != nil || resp.StatusCode != http.StatusOK {
		return "", failed
	}
	return strings.TrimPrefix(string(text), "\ufeff"), nil
}

var markdown = strings.NewReplacer(`\`, `\\`, "*", `\*`, "_", `\_`, "~", `\~`, "`", "\\`", "|", `\|`, ">", `\>`, "[", `\[`, "]", `\]`, "<", `\<`, "#", `\#`)

func clip(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max-1]) + "…"
}

func count(n int, one string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %ss", n, one)
}

func reply(res convert.Result, name, link string) ([]*discordgo.WebhookParams, error) {
	var files []*discordgo.File
	used := map[string]bool{}
	var text strings.Builder
	for i, s := range res.Stages {
		b := res.File(i, name, link)
		base := b.Name
		for n := 2; used[strings.ToLower(planner.FileName(b.Name))]; n++ {
			b.Name = fmt.Sprintf("%s (%d)", base, n)
		}
		used[strings.ToLower(planner.FileName(b.Name))] = true
		j, err := json.MarshalIndent(b, "", "   ")
		if err != nil {
			return nil, err
		}
		files = append(files, &discordgo.File{Name: planner.FileName(b.Name) + ".build", ContentType: "application/json", Reader: bytes.NewReader(j)})

		if len(res.Stages) > 1 {
			fmt.Fprintf(&text, "**%s**\n", markdown.Replace(s.Name))
		}
		parts := []string{count(s.Points, "passive point")}
		if s.WeaponSetPoints > 0 {
			parts = append(parts, fmt.Sprintf("%d per weapon set", s.WeaponSetPoints))
		}
		if s.AscendancyPoints > 0 {
			parts = append(parts, count(s.AscendancyPoints, "ascendancy point"))
		}
		parts = append(parts, count(len(s.Build.Skills), "skill"), count(len(s.Build.Slots), "gear slot"))
		text.WriteString(strings.Join(parts, " · ") + "\n")
		for _, n := range s.Notes {
			text.WriteString("- " + markdown.Replace(n) + "\n")
		}
		for _, l := range s.LeftOut {
			text.WriteString("- Left out: " + markdown.Replace(l) + "\n")
		}
	}
	for _, u := range res.Unused {
		text.WriteString("- Not included: " + markdown.Replace(u) + "\n")
	}
	put := "this file"
	if len(files) > 1 {
		put = "these files"
	}
	embed := &discordgo.MessageEmbed{
		Title:       clip(name, 200),
		Description: clip(text.String(), 3500) + "\n" + fmt.Sprintf(whereToPut, put),
		Color:       0xD9A45B,
	}
	if link != "" {
		embed.URL = "https://" + link
	}
	out := []*discordgo.WebhookParams{{Embeds: []*discordgo.MessageEmbed{embed}}}
	for len(files) > 0 {
		n := min(len(files), filesPerMessage)
		if out[len(out)-1].Files != nil {
			out = append(out, &discordgo.WebhookParams{Content: "More stages:"})
		}
		out[len(out)-1].Files = files[:n]
		files = files[n:]
	}
	return out, nil
}
