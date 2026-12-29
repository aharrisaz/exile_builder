// Command bot runs the Exile Builder Discord bot in a console window.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/gorilla/websocket"
	"golang.org/x/term"

	"github.com/aharrisaz/exile_builder/internal/bot"
	"github.com/aharrisaz/exile_builder/internal/builtin"
	"github.com/aharrisaz/exile_builder/internal/convert"
	"github.com/aharrisaz/exile_builder/internal/pack"
	"github.com/aharrisaz/exile_builder/internal/source"
)

func main() {
	convert.ChildMain()
	if err := run(); err != nil {
		fmt.Println("\n" + err.Error())
		fmt.Print("\nPress Enter to close.")
		fmt.Scanln()
		os.Exit(1)
	}
}

func run() error {
	newToken := flag.Bool("new-token", false, "ask for the bot token again")
	flag.Parse()
	cache, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	home := filepath.Join(cache, "exile_builder")
	if err := os.MkdirAll(home, 0o755); err != nil {
		return err
	}
	tokenFile := filepath.Join(home, "bot-token")
	token, err := bot.LoadToken(tokenFile)
	asked := err != nil || *newToken
	if asked {
		if token, err = askToken(); err != nil {
			return err
		}
	}

	store := &pack.Store{
		Root: filepath.Join(home, "engines"), BaseURL: pack.PublishedURL, BuiltIn: builtin.Engine,
		Client: &http.Client{Timeout: 5 * time.Minute}, Check: convert.Check,
	}
	if _, _, err := store.Current(); err != nil {
		return fmt.Errorf("Couldn't unpack the game data: %w", err)
	}
	session, err := discordgo.New("Bot " + token)
	if err != nil {
		return err
	}
	b := &bot.Bot{Store: store, Fetcher: source.New(), Client: &http.Client{Timeout: 30 * time.Second}}
	fmt.Println("Connecting to Discord...")
	invite, err := b.Start(session)
	if err != nil {
		var rest *discordgo.RESTError
		if websocket.IsCloseError(err, 4004) || errors.As(err, &rest) && rest.Response != nil && rest.Response.StatusCode == http.StatusUnauthorized {
			os.Remove(tokenFile)
			return errors.New("Discord didn't accept that token. Start the bot again and paste a new one.")
		}
		return fmt.Errorf("Couldn't connect to Discord: %w", err)
	}
	defer session.Close()
	if asked { // only remember a token that works
		if err := bot.SaveToken(tokenFile, token); err != nil {
			log.Print("couldn't remember the token: ", err)
		}
	}
	fmt.Println("The bot is running. Keep this window open; close it to stop the bot.")
	fmt.Println("\nTo add it to a server, open this link:\n" + invite + "\n")

	go func() {
		for {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			if updated, err := store.Update(ctx); err != nil {
				log.Print("couldn't check for new game data: ", err)
			} else if updated {
				log.Print("game data updated")
			}
			cancel()
			time.Sleep(6 * time.Hour)
		}
	}()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt)
	<-stop
	return nil
}

func askToken() (string, error) {
	fmt.Println("Paste the bot token from the Discord Developer Portal and press Enter.")
	fmt.Print("Nothing shows while you paste: ")
	b, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Println()
	if err != nil {
		return "", fmt.Errorf("couldn't read the token: %w", err)
	}
	token := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(b)), "Bot "))
	if token == "" {
		return "", errors.New("No token was entered.")
	}
	return token, nil
}
