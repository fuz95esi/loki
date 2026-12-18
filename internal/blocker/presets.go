package blocker

// Preset defines a curated service entry and all of its associated hostnames.
type Preset struct {
	ID      string
	Name    string
	Domains []string
}

// Presets lists popular distracting sites available as one-click toggles.
var Presets = []Preset{
	{
		ID:      "x",
		Name:    "X / Twitter",
		Domains: []string{"x.com", "www.x.com", "mobile.x.com", "api.x.com", "pro.x.com", "twitter.com", "www.twitter.com", "mobile.twitter.com", "api.twitter.com", "t.co"},
	},
	{
		ID:      "reddit",
		Name:    "Reddit",
		Domains: []string{"reddit.com", "www.reddit.com", "old.reddit.com", "new.reddit.com", "sh.reddit.com", "m.reddit.com", "i.redd.it", "v.redd.it", "redd.it"},
	},
	{
		ID:      "youtube",
		Name:    "YouTube",
		Domains: []string{"youtube.com", "www.youtube.com", "m.youtube.com", "music.youtube.com", "youtu.be"},
	},
	{
		ID:      "instagram",
		Name:    "Instagram",
		Domains: []string{"instagram.com", "www.instagram.com", "i.instagram.com"},
	},
	{
		ID:      "tiktok",
		Name:    "TikTok",
		Domains: []string{"tiktok.com", "www.tiktok.com", "m.tiktok.com", "vm.tiktok.com"},
	},
	{
		ID:      "facebook",
		Name:    "Facebook",
		Domains: []string{"facebook.com", "www.facebook.com", "m.facebook.com", "web.facebook.com", "fb.com", "www.fb.com"},
	},
	{
		ID:      "threads",
		Name:    "Threads",
		Domains: []string{"threads.net", "www.threads.net", "threads.com", "www.threads.com"},
	},
	{
		ID:      "bluesky",
		Name:    "Bluesky",
		Domains: []string{"bsky.app", "www.bsky.app", "bsky.social"},
	},
	{
		ID:      "linkedin",
		Name:    "LinkedIn",
		Domains: []string{"linkedin.com", "www.linkedin.com", "m.linkedin.com"},
	},
	{
		ID:      "hackernews",
		Name:    "Hacker News",
		Domains: []string{"news.ycombinator.com"},
	},
	{
		ID:      "twitch",
		Name:    "Twitch",
		Domains: []string{"twitch.tv", "www.twitch.tv", "m.twitch.tv", "clips.twitch.tv"},
	},
	{
		ID:      "netflix",
		Name:    "Netflix",
		Domains: []string{"netflix.com", "www.netflix.com"},
	},
	{
		ID:      "discord",
		Name:    "Discord",
		Domains: []string{"discord.com", "www.discord.com", "discordapp.com", "discord.gg"},
	},
	{
		ID:      "9gag",
		Name:    "9GAG",
		Domains: []string{"9gag.com", "www.9gag.com", "m.9gag.com"},
	},
}

// FindPreset returns the Preset matching id, if any.
func FindPreset(id string) (Preset, bool) {
	for _, p := range Presets {
		if p.ID == id {
			return p, true
		}
	}
	return Preset{}, false
}
