package main

import (
	"errors"
	"fmt"
	"net/netip"
	"sort"
	"strings"
	"time"

	"heckel.io/ntfy/v2/user"
)

const (
	readerUserPrefix = "reader-"
	readerUsage      = "usage: tossling-server reader add <name> <channel>… | list | remove <name> [flags]"
)

type readerInfo struct {
	Name     string
	Topics   []string
	LastUsed time.Time
}

func runReader(args []string) error {
	if len(args) == 0 {
		return errors.New(readerUsage)
	}
	action, positional, flags := args[0], args[1:], []string(nil)
	for i, arg := range positional {
		if strings.HasPrefix(arg, "-") {
			positional, flags = positional[:i], positional[i:]
			break
		}
	}
	opts := parseOptions(flags)
	manager, err := openUserManager(opts.dataDir)
	if err != nil {
		return err
	}
	defer manager.Close()
	switch {
	case action == "add" && len(positional) >= 2:
		name, topics := positional[0], positional[1:]
		token, err := addReader(manager, name, topics)
		if err != nil {
			return err
		}
		channels := strings.Join(topics, ",")
		fmt.Printf("Reader %s. Its token can only read %s:\n\n", name, strings.Join(topics, ", "))
		fmt.Printf("    %s\n\n", token)
		fmt.Printf("    curl -H \"Authorization: Bearer %s\" \"%s/%s/json?poll=1\"\n", token, opts.baseURL, channels)
		return nil
	case action == "list" && len(positional) == 0:
		all, err := readers(manager)
		if err != nil {
			return err
		}
		for _, r := range all {
			used := "never used"
			if !r.LastUsed.IsZero() {
				used = "used " + r.LastUsed.Format("2006-01-02 15:04")
			}
			fmt.Printf("%-24s %-40s %s\n", r.Name, strings.Join(r.Topics, ", "), used)
		}
		return nil
	case action == "remove" && len(positional) == 1:
		if err := removeReader(manager, positional[0]); err != nil {
			return err
		}
		fmt.Printf("Reader %s removed: its token no longer works.\n", positional[0])
		return nil
	}
	return errors.New(readerUsage)
}

// addReader makes a user of its own for a gadget that only shows notifications: whoever takes the token out of it
// can read these channels and nothing else. checkProjectTopic keeps rooms and patterns such as * out.
func addReader(m *user.Manager, name string, topics []string) (token string, err error) {
	if !projectTopic.MatchString(name) {
		return "", fmt.Errorf("%q cannot be a reader name: use up to 64 letters, digits, - and _", name)
	}
	if len(topics) == 0 {
		return "", errors.New("a reader needs at least one channel")
	}
	for _, topic := range topics {
		if err := checkProjectTopic(topic); err != nil {
			return "", err
		}
	}
	username := readerUserPrefix + name
	if _, err := m.User(username); err == nil {
		return "", fmt.Errorf("reader %s already exists, remove it first to get a new token", name)
	} else if !errors.Is(err, user.ErrUserNotFound) {
		return "", err
	}
	password, err := randomString(32)
	if err != nil {
		return "", err
	}
	if err := m.AddUser(username, password, user.RoleUser, false); err != nil {
		return "", err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, m.RemoveUser(username))
		}
	}()
	for _, topic := range topics {
		if err := m.AllowAccess(username, topic, user.PermissionRead); err != nil {
			return "", err
		}
	}
	u, err := m.User(username)
	if err != nil {
		return "", err
	}
	created, err := m.CreateToken(u.ID, "tossling-server reader", neverExpires, netip.IPv4Unspecified(), false)
	if err != nil {
		return "", err
	}
	return created.Value, nil
}

func readers(m *user.Manager) ([]readerInfo, error) {
	users, err := m.Users()
	if err != nil {
		return nil, err
	}
	var out []readerInfo
	for _, u := range users {
		name, ok := strings.CutPrefix(u.Name, readerUserPrefix)
		if !ok {
			continue
		}
		info := readerInfo{Name: name}
		grants, err := m.Grants(u.Name)
		if err != nil {
			return nil, err
		}
		for _, g := range grants {
			info.Topics = append(info.Topics, g.TopicPattern)
		}
		sort.Strings(info.Topics)
		tokens, err := m.Tokens(u.ID)
		if err != nil {
			return nil, err
		}
		for _, t := range tokens {
			if t.LastAccess.Unix() > 0 && t.LastAccess.After(info.LastUsed) && !t.LastOrigin.IsUnspecified() {
				info.LastUsed = t.LastAccess
			}
		}
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func removeReader(m *user.Manager, name string) error {
	username := readerUserPrefix + name
	if _, err := m.User(username); errors.Is(err, user.ErrUserNotFound) {
		return fmt.Errorf("no reader %s", name)
	} else if err != nil {
		return err
	}
	return m.RemoveUser(username)
}
