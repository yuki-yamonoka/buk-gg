package common

import "time"

type Settings struct {
	Discords  []*DiscordUser   `json:"discords"`
	Minecraft []*MinecraftLink `json:"minecraft"`
}

// MinecraftLink is one Microsoft account linked to a BCC person. The XUID identifies the
// Microsoft (Xbox) account; Java fields are empty when the account has no Java profile.
type MinecraftLink struct {
	XUID          string    `json:"xuid"`
	Gamertag      string    `json:"gamertag"`
	FloodgateUUID string    `json:"floodgateUuid"`
	FloodgateName string    `json:"floodgateName"`
	JavaUUID      string    `json:"javaUuid,omitempty"`
	JavaName      string    `json:"javaName,omitempty"`
	LinkedAt      time.Time `json:"linkedAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

// MinecraftLinkRecord is the index entry (collection minecraftLinks, keyed by XUID) that
// ties a Microsoft account to exactly one BCC person.
type MinecraftLinkRecord struct {
	PersonID string
	Link     MinecraftLink
}

type DiscordUser struct {
	ID            string `json:"id"`
	Username      string `json:"username"`
	Discriminator string `json:"discriminator"`
}

type Config struct {
	GuildIDs     []string `json:"guildIds"`
	MemberRoleID string   `json:"memberRoleId"`
	AdminIDs     []string `json:"adminIds"`
}

type Guild struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Icon   string `json:"icon"`
	Joined bool   `json:"joined"`
}

type User struct {
	ID      string `json:"id"`
	IsAdmin bool   `json:"isAdmin"`
}
