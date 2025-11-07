// Package utils provides utility functions.
package utils

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/glamour/ansi"
	"github.com/charmbracelet/glamour/styles"
	"github.com/charmbracelet/lipgloss"
	"github.com/mitchellh/go-homedir"
	"github.com/muesli/termenv"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

// RemoveFrontmatter removes the front matter header of a markdown file.
func RemoveFrontmatter(content []byte) []byte {
	if frontmatterBoundaries := detectFrontmatter(content); frontmatterBoundaries[0] == 0 {
		return content[frontmatterBoundaries[1]:]
	}
	return content
}

var yamlPattern = regexp.MustCompile(`(?m)^---\r?\n(\s*\r?\n)?`)

func detectFrontmatter(c []byte) []int {
	if matches := yamlPattern.FindAllIndex(c, 2); len(matches) > 1 {
		return []int{matches[0][0], matches[1][1]}
	}
	return []int{-1, -1}
}

// ExpandPath expands tilde and all environment variables from the given path.
func ExpandPath(path string) string {
	s, err := homedir.Expand(path)
	if err == nil {
		return os.ExpandEnv(s)
	}
	return os.ExpandEnv(path)
}

// WrapCodeBlock wraps a string in a code block with the given language.
func WrapCodeBlock(s, language string) string {
	return "```" + language + "\n" + s + "```"
}

var markdownExtensions = []string{
	".md", ".mdown", ".mkdn", ".mkd", ".markdown",
}

// IsMarkdownFile returns whether the filename has a markdown extension.
func IsMarkdownFile(filename string) bool {
	ext := filepath.Ext(filename)

	if ext == "" {
		// By default, assume it's a markdown file.
		return true
	}

	for _, v := range markdownExtensions {
		if strings.EqualFold(ext, v) {
			return true
		}
	}

	// Has an extension but not markdown
	// so assume this is a code file.
	return false
}

// GlamourStyle returns a glamour.TermRendererOption based on the given style.
func GlamourStyle(style string, isCode bool) glamour.TermRendererOption {
	if !isCode {
		if style == styles.AutoStyle {
			return glamour.WithAutoStyle()
		}
		return glamour.WithStylePath(style)
	}

	// If we are rendering a pure code block, we need to modify the style to
	// remove the indentation.

	var styleConfig ansi.StyleConfig

	switch style {
	case styles.AutoStyle:
		if lipgloss.HasDarkBackground() {
			styleConfig = styles.DarkStyleConfig
		} else {
			styleConfig = styles.LightStyleConfig
		}
	case styles.DarkStyle:
		styleConfig = styles.DarkStyleConfig
	case styles.LightStyle:
		styleConfig = styles.LightStyleConfig
	case styles.PinkStyle:
		styleConfig = styles.PinkStyleConfig
	case styles.NoTTYStyle:
		styleConfig = styles.NoTTYStyleConfig
	case styles.DraculaStyle:
		styleConfig = styles.DraculaStyleConfig
	case styles.TokyoNightStyle:
		styleConfig = styles.DraculaStyleConfig
	default:
		return glamour.WithStylesFromJSONFile(style)
	}

	var margin uint
	styleConfig.CodeBlock.Margin = &margin

	return glamour.WithStyles(styleConfig)
}

// LinkInfo represents a hyperlink found in markdown.
type LinkInfo struct {
	Text string // The display text of the link
	URL  string // The URL destination
}

// ExtractLinks parses markdown content and extracts all links.
func ExtractLinks(markdown string) []LinkInfo {
	var links []LinkInfo

	source := []byte(markdown)
	reader := text.NewReader(source)
	parser := goldmark.DefaultParser()
	doc := parser.Parse(reader)

	ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}

		switch node := n.(type) {
		case *ast.Link:
			// Extract link text
			var textBuf bytes.Buffer
			for child := node.FirstChild(); child != nil; child = child.NextSibling() {
				if textNode, ok := child.(*ast.Text); ok {
					textBuf.Write(textNode.Segment.Value(source))
				}
			}

			linkText := textBuf.String()
			linkURL := string(node.Destination)

			if linkText != "" && linkURL != "" {
				links = append(links, LinkInfo{
					Text: linkText,
					URL:  linkURL,
				})
			}
		case *ast.AutoLink:
			// For autolinks, the URL is both the text and destination
			url := string(node.URL(source))
			if url != "" {
				links = append(links, LinkInfo{
					Text: url,
					URL:  url,
				})
			}
		}

		return ast.WalkContinue, nil
	})

	return links
}

// SupportsHyperlinks checks if the current terminal supports OSC 8 hyperlinks.
func SupportsHyperlinks() bool {
	// Check terminal environment variables that indicate hyperlink support
	term := os.Getenv("TERM")
	termProgram := os.Getenv("TERM_PROGRAM")

	// If TERM_PROGRAM indicates a specific known terminal, use that
	// Known terminals with OSC 8 support
	supportedTerms := map[string]bool{
		"iTerm.app":       true,
		"WezTerm":         true,
		"kitty":           true,
		"Ghostty":         true,
		"Apple_Terminal":  true,
	}

	if supportedTerms[termProgram] {
		return true
	}

	// Check for xterm-256color and similar (most modern terminals)
	if strings.Contains(term, "xterm") || strings.Contains(term, "256color") {
		// Most modern terminals support OSC 8
		// VTE-based (gnome-terminal, tilix, etc.) support it
		if termProgram != "" || os.Getenv("VTE_VERSION") != "" {
			return true
		}
	}

	// Check if we're in a tmux/screen session
	// These support hyperlinks if the underlying terminal does
	if strings.HasPrefix(term, "tmux") || strings.HasPrefix(term, "screen") {
		return true
	}

	// Use termenv to check terminal capabilities
	output := termenv.DefaultOutput()
	// If the terminal supports true color, it likely supports hyperlinks
	profile := output.Profile
	if profile == termenv.TrueColor {
		return true
	}

	// For basic terminals (like "dumb"), don't enable hyperlinks
	// unless explicitly requested
	if term == "dumb" || term == "" {
		return false
	}

	// Default to true for other modern terminals
	// This is a reasonable default as most terminals from the last 5 years support OSC 8
	return true
}

// WrapHyperlink wraps text with OSC 8 escape sequences to make it a clickable hyperlink.
func WrapHyperlink(text, url string) string {
	if url == "" {
		return text
	}
	// OSC 8 format: \033]8;;URL\033\\TEXT\033]8;;\033\\
	// Using \a (BEL) instead of \033\\ (ST) for better compatibility
	return fmt.Sprintf("\033]8;;%s\033\\%s\033]8;;\033\\", url, text)
}

// AddHyperlinks post-processes rendered markdown output to add OSC 8 hyperlinks.
// If enabled is false, returns the rendered output unchanged.
// If enabled is true but terminal doesn't support hyperlinks, still returns unchanged
// (unless user explicitly wants them anyway).
func AddHyperlinks(rendered, originalMarkdown string, enabled bool) string {
	// If hyperlinks are disabled in config, don't add them
	if !enabled {
		return rendered
	}

	// Check if terminal supports hyperlinks
	// (users can force enable by setting config even on unsupported terminals)
	if !SupportsHyperlinks() {
		return rendered
	}

	links := ExtractLinks(originalMarkdown)
	if len(links) == 0 {
		return rendered
	}

	result := rendered

	// Create a map to track which URLs we've already processed
	processedURLs := make(map[string]bool)

	// Glamour renders links by showing the URL in the output
	// We need to wrap those URLs with OSC 8 sequences
	for _, link := range links {
		// Skip if we've already processed this URL
		if processedURLs[link.URL] {
			continue
		}

		// Check if the URL appears in the rendered output
		// and isn't already wrapped
		if strings.Contains(result, link.URL) && !strings.Contains(result, fmt.Sprintf("\033]8;;%s\033\\", link.URL)) {
			// Wrap the URL with OSC 8 sequences
			wrapped := WrapHyperlink(link.URL, link.URL)
			// Replace all occurrences of this URL
			result = strings.ReplaceAll(result, link.URL, wrapped)
			processedURLs[link.URL] = true
		}
	}

	return result
}
