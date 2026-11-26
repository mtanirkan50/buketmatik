package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"buketmatik/internal/enigma"
	"buketmatik/internal/i18n"
)

// The settings file can come in through the web interface as well: loading
// it does what copying config.xml to the receiver does, and the receiver's
// current setup can be saved as such a file to set up the next receiver.

// ErrNoConfigFile means the service was started without a config.xml path.
var ErrNoConfigFile = i18n.Error("This receiver has no place for a settings file")

// LoadConfigFile checks a settings file, keeps it as config.xml and applies
// it at once; sources are then refreshed and the lists sent to the TV in the
// background. A file that does not check out changes nothing.
func (a *App) LoadConfigFile(data []byte) error {
	if a.cfg.ConfigFile == "" {
		return ErrNoConfigFile
	}
	cfg, err := ParseProvision(data)
	if err == nil {
		err = checkProvision(cfg)
	}
	if err != nil {
		return fmt.Errorf(i18n.T("This is not a usable settings file: %w"), err)
	}
	if err := os.MkdirAll(filepath.Dir(a.cfg.ConfigFile), 0o755); err != nil {
		return err
	}
	// It holds MACs and passwords: readable by root only.
	if err := enigma.WriteFileAtomic(a.cfg.ConfigFile, data); err != nil {
		return err
	}
	os.Chmod(a.cfg.ConfigFile, 0o600)
	ids, err := a.Provision(data)
	if err != nil {
		return err
	}
	a.bgWork.Add(1)
	go func() {
		defer a.bgWork.Done()
		ctx := a.bg
		if ctx == nil {
			ctx = context.Background()
		}
		for _, id := range ids {
			a.RefreshSource(ctx, id)
		}
		a.applyIfDirty(ctx)
	}()
	return nil
}

// checkProvision runs the checks Provision makes before it changes anything.
func checkProvision(cfg ProvisionConfig) error {
	for _, s := range cfg.Suppliers {
		if enabled, set := xmlBool(s.Enabled); set && !enabled {
			continue
		}
		if _, err := s.input(); err != nil {
			return fmt.Errorf("%s: %w", strings.TrimSpace(s.Name), err)
		}
	}
	if n, set, err := intSetting(cfg.StreamType); err != nil || (set && n != 4097 && n != 5001 && n != 5002) {
		return errors.New("<streamtype> must be 4097, 5001 or 5002")
	}
	if n, set, err := intSetting(cfg.RefreshHour); err != nil || (set && (n < -1 || n > 23)) {
		return errors.New("<refreshhour> must be -1 or 0..23")
	}
	return nil
}

var (
	languageElement = regexp.MustCompile(`(?s)<language\s*/>|<language\s*>.*?</language\s*>`)
	configOpen      = regexp.MustCompile(`<config(\s[^>]*)?>`)
)

// insideComment reports whether position i of an XML text is in a comment.
func insideComment(text string, i int) bool {
	return strings.LastIndex(text[:i], "<!--") > strings.LastIndex(text[:i], "-->")
}

// firstOutsideComments is the first match of re that is not commented out.
func firstOutsideComments(re *regexp.Regexp, text string) []int {
	for _, loc := range re.FindAllStringIndex(text, -1) {
		if !insideComment(text, loc[0]) {
			return loc
		}
	}
	return nil
}

// withLanguage sets <language> in a settings file and leaves the rest of the
// text as it is.
func withLanguage(text, lang string) (string, error) {
	el := "<language>" + lang + "</language>"
	if loc := firstOutsideComments(languageElement, text); loc != nil {
		text = text[:loc[0]] + el + text[loc[1]:]
	} else if loc := firstOutsideComments(configOpen, text); loc != nil {
		text = text[:loc[1]] + "\n  " + el + text[loc[1]:]
	} else {
		return "", ErrBrokenConfigFile
	}
	if cfg, err := ParseProvision([]byte(text)); err != nil || cfg.Language != lang {
		return "", ErrBrokenConfigFile
	}
	return text, nil
}

// ErrBrokenConfigFile: the settings file on the receiver cannot be read, so
// the language cannot be written into it.
var ErrBrokenConfigFile = i18n.Error("The settings file on the receiver has a mistake: load a correct one first")

// SetLanguage fixes the language of the web interface and the TV ("tr",
// "de", "en"), or lets it follow the receiver's menu again ("auto"). It is
// kept as <language> in config.xml, where the TV plugin reads it as well.
// Only that line changes, and the file is not applied again because of it,
// so the playlists stay as they are.
func (a *App) SetLanguage(lang string) error {
	lang = strings.ToLower(strings.TrimSpace(lang))
	if lang == "" {
		lang = "auto"
	}
	if lang != "auto" && !slices.Contains(i18n.Languages, lang) {
		return i18n.Error("Unknown language")
	}
	if a.cfg.ConfigFile == "" {
		return ErrNoConfigFile
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	old, err := os.ReadFile(a.cfg.ConfigFile)
	missing := errors.Is(err, fs.ErrNotExist)
	if err != nil && !missing {
		return err
	}
	text := "<config>\n  <language>" + lang + "</language>\n</config>\n"
	if !missing {
		if text, err = withLanguage(string(old), lang); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(a.cfg.ConfigFile), 0o755); err != nil {
		return err
	}
	if err := enigma.WriteFileAtomic(a.cfg.ConfigFile, []byte(text)); err != nil {
		return err
	}
	os.Chmod(a.cfg.ConfigFile, 0o600)
	// The file was applied as it was (or there was none): with only the
	// language changed, it counts as applied, so tablet edits made since
	// stay. A file still waiting to be applied is applied as a whole.
	sum := sha256.Sum256(old)
	if missing || hex.EncodeToString(sum[:]) == a.st.ProvisionHash {
		sum = sha256.Sum256([]byte(text))
		a.st.ProvisionHash = hex.EncodeToString(sum[:])
		a.save()
	}
	i18n.SetOverride(lang)
	return nil
}

// ExportConfig writes the receiver's playlists and settings as a settings
// file. Uploaded playlist files are left out: they live on this receiver
// only. The file carries MACs and passwords.
func (a *App) ExportConfig() []byte {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.st.Settings
	bit := func(b bool) string {
		if b {
			return "1"
		}
		return "0"
	}
	cfg := ProvisionConfig{
		Language:    "auto",
		StreamType:  strconv.Itoa(s.ServiceType),
		RefreshHour: strconv.Itoa(s.RefreshHour),
		BouquetTop:  bit(s.BouquetsOnTop),
		Picons:      bit(s.Picons),
	}
	if o := i18n.Override(); o != "" {
		cfg.Language = o
	}
	for _, src := range a.st.Sources {
		if src.Type == "file" {
			continue
		}
		sup := ProvisionSupplier{
			Name: src.Name, Enabled: "1", Type: src.Type, EPGURL: src.EPGURL,
			AllBouquet:    bit(src.AutoBouquets),
			BouquetPrefix: src.BouquetName,
			IncludeGroups: strings.Join(src.IncludeGroup, ", "),
			ExcludeGroups: strings.Join(src.ExcludeGroup, ", "),
		}
		switch src.Type {
		case "stalker":
			sup.Portal, sup.MAC, sup.Serial = src.Server, src.MAC, src.Serial
			sup.DeviceID, sup.DeviceID2 = src.DeviceID, src.DeviceID2
			sup.Username, sup.Password = src.Username, src.Password
		case "xtream":
			sup.Server, sup.Username, sup.Password = src.Server, src.Username, src.Password
		case "m3u":
			sup.M3UURL = src.URL
		}
		cfg.Suppliers = append(cfg.Suppliers, sup)
	}
	out, _ := xml.MarshalIndent(cfg, "", "  ")
	head := "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n" +
		"<!-- BuketMatik settings: load it on another receiver in the web interface (Settings),\n" +
		"     or copy it to /etc/buketmatik/config.xml. It contains MACs and passwords. -->\n"
	return append([]byte(head), append(out, '\n')...)
}
