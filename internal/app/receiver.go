package app

import (
	"context"
	"errors"
	"path/filepath"

	"buketmatik/internal/enigma"
	"buketmatik/internal/i18n"
)

func (a *App) receiverStore() enigma.ReceiverStore {
	return enigma.ReceiverStore{Dir: a.cfg.E2Dir, BackupDir: filepath.Join(a.cfg.DataDir, "receiver-undo")}
}
func (a *App) ReceiverBouquets() ([]enigma.ReceiverBouquet, error) {
	a.applyMu.Lock()
	defer a.applyMu.Unlock()
	return a.receiverStore().List()
}
func (a *App) ReceiverBouquet(ctx context.Context, id string) (enigma.ReceiverBouquet, error) {
	a.applyMu.Lock()
	b, err := a.receiverStore().Read(id)
	a.applyMu.Unlock()
	if err != nil {
		return b, err
	}
	// Enigma2's own database knows most names; its web interface the rest.
	refs := unnamed(b)
	if len(refs) == 0 {
		return b, nil
	}
	name(b, enigma.ServiceNames(a.cfg.E2Dir, refs))
	if len(unnamed(b)) == 0 {
		return b, nil
	}
	a.mu.Lock()
	settings := a.st.Settings
	a.mu.Unlock()
	if services, err := a.webif(settings).Services(ctx, id); err == nil {
		names := map[string]string{}
		for _, svc := range services {
			names[svc.Reference] = svc.Name
		}
		name(b, names)
	}
	return b, nil
}

// unnamed are the references of the entries the bouquet has no name for.
func unnamed(b enigma.ReceiverBouquet) (refs []string) {
	for _, c := range b.Channels {
		if c.Unnamed {
			refs = append(refs, c.Reference)
		}
	}
	return refs
}

func name(b enigma.ReceiverBouquet, names map[string]string) {
	for i, c := range b.Channels {
		if name := names[c.Reference]; name != "" && c.Unnamed {
			b.Channels[i].Name, b.Channels[i].Unnamed = name, false
		}
	}
}

type ReceiverResult struct {
	Bouquet enigma.ReceiverBouquet `json:"bouquet"`
	Warning string                 `json:"warning,omitempty"`
}

func (a *App) ReloadReceiverBouquets(ctx context.Context) error {
	a.applyMu.Lock()
	defer a.applyMu.Unlock()
	return a.reloadReceiver(ctx)
}
func (a *App) reloadReceiver(ctx context.Context) error {
	a.mu.Lock()
	settings := a.st.Settings
	a.mu.Unlock()
	return a.reloadLists(ctx, settings)
}
func (a *App) receiverResult(ctx context.Context, b enigma.ReceiverBouquet, err error) (ReceiverResult, error) {
	if err != nil {
		return ReceiverResult{}, err
	}
	result := ReceiverResult{Bouquet: b}
	if err := a.reloadReceiver(ctx); err != nil {
		result.Warning = i18n.T("The file was saved, but the receiver did not reload the lists: %v", err)
	}
	return result, nil
}
func (a *App) SaveReceiverBouquet(ctx context.Context, id string, p enigma.ReceiverPatch) (ReceiverResult, error) {
	a.applyMu.Lock()
	defer a.applyMu.Unlock()
	b, err := a.receiverStore().Save(id, p)
	return a.receiverResult(ctx, b, err)
}
func (a *App) UndoReceiverBouquet(ctx context.Context, id, revision string) (ReceiverResult, error) {
	a.applyMu.Lock()
	defer a.applyMu.Unlock()
	b, err := a.receiverStore().Undo(id, revision)
	return a.receiverResult(ctx, b, err)
}
func (a *App) CopyReceiverBouquet(ctx context.Context, id, revision, name string) (ReceiverResult, error) {
	a.applyMu.Lock()
	defer a.applyMu.Unlock()
	b, err := a.receiverStore().Copy(id, revision, name)
	return a.receiverResult(ctx, b, err)
}
func (a *App) RenameReceiverBouquet(ctx context.Context, id, revision, name string) (ReceiverResult, error) {
	a.applyMu.Lock()
	defer a.applyMu.Unlock()
	b, err := a.receiverStore().Rename(id, revision, name)
	return a.receiverResult(ctx, b, err)
}

// DeleteReceiverBouquet returns a warning when the bouquet is unregistered but
// its file stayed behind or Enigma2 did not re-read its lists.
func (a *App) DeleteReceiverBouquet(ctx context.Context, id, revision string) (string, error) {
	a.applyMu.Lock()
	defer a.applyMu.Unlock()
	var warning string
	err := a.receiverStore().Delete(id, revision)
	if errors.Is(err, enigma.ErrReceiverFileLeft) {
		// Unregistered already: Enigma2 must still re-read its lists.
		warning, err = err.Error()+". ", nil
	}
	if err != nil {
		return "", err
	}
	if err := a.reloadReceiver(ctx); err != nil {
		warning += i18n.T("The bouquet was deleted, but the receiver did not reload the lists: %v", err)
	}
	return warning, nil
}
