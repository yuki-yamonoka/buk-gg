package main

import (
	"github.com/fredrikved/buk-gg/backend/auth0"
	"github.com/fredrikved/buk-gg/backend/discord"
	"github.com/fredrikved/buk-gg/backend/microsoft"
	"github.com/fredrikved/buk-gg/backend/minecraft"
	"os"
	"strings"
)

type firestoreConfig struct {
	ProjectID string
}

type envConfig struct {
	Port      string
	Auth0     auth0.Config
	Firestore firestoreConfig
	Discord   discord.Config
	Microsoft microsoft.Config
	Minecraft minecraft.Config
}

func splitList(v string) []string {
	var out []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func envBool(name string, def bool) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(name))) {
	case "1", "true", "yes":
		return true
	case "0", "false", "no":
		return false
	}
	return def
}

func envDefault(name, def string) string {
	if v, ok := os.LookupEnv(name); ok {
		return v
	}
	return def
}

func getEnvConfig() envConfig {
	audiences := strings.Split(os.Getenv("AUTH0_AUDIENCES"), ",")
	return envConfig{
		Port: os.Getenv("PORT"),
		Discord: discord.Config{
			ClientID:     os.Getenv("DISCORD_CLIENT_ID"),
			ClientSecret: os.Getenv("DISCORD_CLIENT_SECRET"),
			BotToken:     os.Getenv("DISCORD_BOT_TOKEN"),
		},
		Auth0: auth0.Config{
			Audiences: audiences,
			Domain:    os.Getenv("AUTH0_DOMAIN"),
		},
		// Azure app registration for "Link Microsoft account". The secret comes from the
		// deployment's secret store, never from the repo.
		Microsoft: microsoft.Config{
			ClientID:     os.Getenv("MICROSOFT_CLIENT_ID"),
			ClientSecret: os.Getenv("MICROSOFT_CLIENT_SECRET"),
			RedirectURIs: splitList(os.Getenv("MICROSOFT_REDIRECT_URIS")),
		},
		Minecraft: minecraft.Config{
			ProxyAPIKey:            os.Getenv("PROXY_API_KEY"),
			RequireMembership:      envBool("MINECRAFT_REQUIRE_MEMBERSHIP", true),
			FloodgatePrefix:        envDefault("FLOODGATE_PREFIX", "."),
			FloodgateReplaceSpaces: envBool("FLOODGATE_REPLACE_SPACES", true),
		},
		Firestore: firestoreConfig{
			ProjectID: os.Getenv("FIRESTORE_PROJECT_ID"),
		},
	}
}
