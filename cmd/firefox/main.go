package main

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type feedConfig struct {
	Product  string
	Channels []channelConfig
}

type channelConfig struct {
	Channel     string
	Title       string
	Description string
	File        string
	Link        string
	VersionLink string
	Thumbnail   string
}

type releaseNote struct {
	Title       string `json:"title"`
	Slug        string `json:"slug"`
	Version     string `json:"version"`
	ReleaseDate string `json:"release_date"`
	Product     string `json:"product"`
	Channel     string `json:"channel"`
	IsPublic    bool   `json:"is_public"`
}

type rssDocument struct {
	XMLName xml.Name   `xml:"rss"`
	Version string     `xml:"version,attr"`
	MediaNS string     `xml:"xmlns:media,attr"`
	Channel rssChannel `xml:"channel"`
}

type rssChannel struct {
	Title         string    `xml:"title"`
	Link          string    `xml:"link"`
	Description   string    `xml:"description"`
	LastBuildDate string    `xml:"lastBuildDate"`
	PubDate       string    `xml:"pubDate"`
	Language      string    `xml:"language"`
	Generator     string    `xml:"generator"`
	TTL           int       `xml:"ttl"`
	Items         []rssItem `xml:"item"`
}

type rssItem struct {
	Title       string       `xml:"title"`
	Description string       `xml:"description"`
	Link        string       `xml:"link"`
	GUID        rssGUID      `xml:"guid"`
	PubDate     string       `xml:"pubDate"`
	Thumbnail   rssThumbnail `xml:"media:thumbnail"`
}

type rssGUID struct {
	IsPermaLink bool   `xml:"isPermaLink,attr"`
	Value       string `xml:",chardata"`
}

type rssThumbnail struct {
	URL    string `xml:"url,attr"`
	Width  int    `xml:"width,attr"`
	Height int    `xml:"height,attr"`
}

var firefoxConfig = []feedConfig{
	{
		Product: "Firefox",
		Channels: []channelConfig{
			{Channel: "Release", Title: "Firefox", Description: "Firefox Desktop Release Notes", File: "release.xml", Link: "https://www.mozilla.org/en-US/firefox/notes/", VersionLink: "https://www.mozilla.org/en-US/firefox/{version}/releasenotes/", Thumbnail: "https://dusk-beep.github.io/firefox-release-notes-feed/thumbnails/firefox-browser.png"},
			{Channel: "Beta", Title: "Firefox Beta & Developer Edition", Description: "Firefox Desktop Beta & Developer Edition Release Notes", File: "beta.xml", Link: "https://www.mozilla.org/en-US/firefox/beta/notes/", VersionLink: "https://www.mozilla.org/en-US/firefox/{version}/releasenotes/", Thumbnail: "https://dusk-beep.github.io/firefox-release-notes-feed/thumbnails/firefox-beta.png"},
			{Channel: "Nightly", Title: "Firefox Nightly", Description: "Firefox Desktop Nightly Release Notes", File: "nightly.xml", Link: "https://www.mozilla.org/en-US/firefox/nightly/notes/", VersionLink: "https://www.mozilla.org/en-US/firefox/{version}/releasenotes/", Thumbnail: "https://dusk-beep.github.io/firefox-release-notes-feed/thumbnails/firefox-nightly.png"},
		},
	},
	{
		Product: "Firefox for Android",
		Channels: []channelConfig{
			{Channel: "Release", Title: "Firefox for Android", Description: "Firefox for Android Release Notes", File: "android.xml", Link: "https://www.mozilla.org/en-US/firefox/android/notes/", VersionLink: "https://www.mozilla.org/en-US/firefox/android/{version}/releasenotes/", Thumbnail: "https://dusk-beep.github.io/firefox-release-notes-feed/thumbnails/firefox-android.png"},
		},
	},
	{
		Product: "Firefox for iOS",
		Channels: []channelConfig{
			{Channel: "Release", Title: "Firefox for iOS", Description: "Firefox for iOS Release Notes", File: "ios.xml", Link: "https://www.mozilla.org/en-US/firefox/ios/notes/", VersionLink: "https://www.mozilla.org/en-US/firefox/ios/{version}/releasenotes/", Thumbnail: "https://dusk-beep.github.io/firefox-release-notes-feed/thumbnails/firefox-ios.png"},
		},
	},
}

func main() {
	sourceDir := flag.String("source", "release-notes/releases", "directory containing release-note JSON files")
	feedFile := flag.String("feed", "", "feed filename from firefoxConfig")
	flag.Parse()

	if *feedFile == "" {
		log.Fatal("specify -feed (release.xml, beta.xml, nightly.xml, android.xml, ios.xml)")
	}

	if err := run(*sourceDir, *feedFile); err != nil {
		log.Fatal(err)
	}
}

func run(sourceDir, feedFile string) error {
	notes, err := loadReleaseNotes(sourceDir)
	if err != nil {
		return err
	}

	for _, product := range firefoxConfig {
		for _, channel := range product.Channels {
			if channel.File != feedFile {
				continue
			}

			data, err := buildRSS(product.Product, channel, notes, time.Now())
			if err != nil {
				return fmt.Errorf("build %s: %w", feedFile, err)
			}

			if _, err := os.Stdout.Write(data); err != nil {
				return fmt.Errorf("write RSS to stdout: %w", err)
			}
			return nil
		}
	}

	return fmt.Errorf("unknown feed %q", feedFile)
}

func loadReleaseNotes(dir string) ([]releaseNote, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read release notes directory %q: %w", dir, err)
	}
	var notes []releaseNote
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), "firefox-") || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", path, err)
		}
		var one releaseNote
		if err := json.Unmarshal(data, &one); err == nil && one.ReleaseDate != "" {
			notes = append(notes, one)
			continue
		}
		var many []releaseNote
		if err := json.Unmarshal(data, &many); err != nil {
			return nil, fmt.Errorf("decode %s: %w", path, err)
		}
		notes = append(notes, many...)
	}
	if len(notes) == 0 {
		return nil, errors.New("no release notes found; expected firefox-*.json files")
	}
	return notes, nil
}

func buildRSS(product string, config channelConfig, notes []releaseNote, now time.Time) ([]byte, error) {
	type datedNote struct {
		note releaseNote
		date time.Time
	}
	var selected []datedNote
	for _, note := range notes {
		if !note.IsPublic || note.Product != product || note.Channel != config.Channel {
			continue
		}
		date, err := parseReleaseDate(note.ReleaseDate)
		if err != nil {
			return nil, fmt.Errorf("invalid release_date %q for %q: %w", note.ReleaseDate, note.Slug, err)
		}
		selected = append(selected, datedNote{note: note, date: date})
	}
	sort.Slice(selected, func(i, j int) bool { return selected[i].date.After(selected[j].date) })
	if len(selected) > 20 {
		selected = selected[:20]
	}

	pubDate := now
	if len(selected) > 0 {
		pubDate = selected[0].date
	}
	items := make([]rssItem, 0, len(selected))
	for _, entry := range selected {
		note := entry.note
		items = append(items, rssItem{
			Title:       note.Title,
			Description: fmt.Sprintf("Version %s, first offered to %s channel users on %s", note.Version, config.Channel, entry.date.UTC().Format("January 2, 2006")),
			Link:        strings.ReplaceAll(config.VersionLink, "{version}", note.Version),
			GUID:        rssGUID{IsPermaLink: false, Value: note.Slug},
			PubDate:     entry.date.UTC().Format(time.RFC1123Z),
			Thumbnail:   rssThumbnail{URL: config.Thumbnail, Width: 960, Height: 540},
		})
	}

	doc := rssDocument{
		Version: "2.0",
		MediaNS: "http://search.yahoo.com/mrss/",
		Channel: rssChannel{
			Title: config.Title, Link: config.Link, Description: config.Description,
			LastBuildDate: now.UTC().Format(time.RFC1123Z),
			PubDate:       pubDate.UTC().Format(time.RFC1123Z),
			Language:      "en-US", Generator: "Go", TTL: 180, Items: items,
		},
	}
	var buf bytes.Buffer
	buf.WriteString(xml.Header)
	enc := xml.NewEncoder(&buf)
	enc.Indent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return nil, fmt.Errorf("encode RSS XML: %w", err)
	}
	buf.WriteByte('\n')
	return buf.Bytes(), nil
}

func parseReleaseDate(value string) (time.Time, error) {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02", "2006-01-02T15:04:05"} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed, nil
		}
	}
	return time.Time{}, fmt.Errorf("unsupported date format")
}
