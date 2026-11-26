package app

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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
