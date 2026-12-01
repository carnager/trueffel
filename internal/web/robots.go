package web

import (
	"bufio"
	"context"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// robots is what a site's robots.txt says to everyone, and to AI readers.
type robots struct {
	rules []struct {
		allow bool
		re    *regexp.Regexp
		n     int
	}
	delay int
	noAI  bool
}

// the readers of the providers the scoring tools belong to
var aiAgents = map[string]bool{"claudebot": true, "claude-web": true, "anthropic-ai": true, "gptbot": true, "google-extended": true}

func readRobots(ctx context.Context, site string) (robots, error) {
	u, err := url.Parse(site)
	if err != nil {
		return robots{}, err
	}
	raw, err := get(ctx, u.Scheme+"://"+u.Host+"/robots.txt")
	if ctx.Err() != nil {
		return robots{}, ctx.Err()
	}
	if err != nil {
		return robots{}, nil // no rules
	}
	return parseRobots(string(raw)), nil
}

func parseRobots(s string) (r robots) {
	var agents []string
	inRules := false
	sc := bufio.NewScanner(strings.NewReader(s))
	for sc.Scan() {
		line, _, _ := strings.Cut(sc.Text(), "#")
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
		if k == "user-agent" {
			if inRules {
				agents, inRules = nil, false
			}
			agents = append(agents, strings.ToLower(v))
			continue
		}
		inRules = true
		for _, a := range agents {
			if k == "disallow" && v == "/" && aiAgents[a] {
				r.noAI = true
			}
			if a != "*" {
				continue
			}
			switch k {
			case "allow", "disallow":
				if v == "" {
					continue
				}
				p := strings.ReplaceAll(regexp.QuoteMeta(strings.TrimSuffix(v, "$")), `\*`, ".*")
				if strings.HasSuffix(v, "$") {
					p += "$"
				}
				if re, err := regexp.Compile("^" + p); err == nil {
					r.rules = append(r.rules, struct {
						allow bool
						re    *regexp.Regexp
						n     int
					}{k == "allow", re, len(v)})
				}
			case "crawl-delay":
				if n, err := strconv.ParseFloat(v, 64); err == nil && n > 0 {
					r.delay = max(r.delay, min(int(n+0.5), 300))
				}
			case "content-signal":
				if strings.Contains(strings.ReplaceAll(strings.ToLower(v), " ", ""), "ai-input=no") {
					r.noAI = true
				}
			}
		}
	}
	return r
}

// allows follows the longest rule that matches.
func (r robots) allows(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	best, ok := -1, true
	for _, x := range r.rules {
		if x.re.MatchString(u.RequestURI()) && (x.n > best || x.n == best && x.allow) {
			best, ok = x.n, x.allow
		}
	}
	return ok
}
