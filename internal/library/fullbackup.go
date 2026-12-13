package library

import (
	"setupman/internal/backupfolder"
	"setupman/internal/fullbackup"
	"setupman/internal/game"
)

// CreateFullBackup makes a full SetupMan backup: the library, settings and a fresh ACC setups
// folder backup of every game that has a folder (spec D-82, D-92).
func (l *Library) CreateFullBackup(fb *fullbackup.Store, reason string) (fullbackup.Summary, error) {
	if l.db == nil {
		return fullbackup.Summary{}, ErrNoHistory
	}
	folders := map[fullbackup.FolderRef]string{}
	if l.Backups != nil {
		sums, err := l.BackupAllFolders()
		if err != nil {
			return fullbackup.Summary{}, err
		}
		for _, s := range sums {
			folders[fullbackup.FolderRef{Game: s.Game, ID: s.ID}] = l.Backups.Path(s.Game, s.ID)
		}
	}
	return fb.Create(reason, l.db, folders)
}

// TelemetryDirs are the telemetry folders of the games shown, for the backup folder (D-235).
func (l *Library) TelemetryDirs() []backupfolder.GameDir {
	var out []backupfolder.GameDir
	for _, g := range l.games {
		if dir, own := l.teleFolder(g), l.ownRecordFolder(g); dir != "" || own != "" {
			out = append(out, backupfolder.GameDir{Game: g.ID(), Dir: dir, Active: l.recordingGame(g.ID()), Own: own})
		}
	}
	return out
}

// recordingGame: a session of the game is being recorded.
func (l *Library) recordingGame(id string) bool {
	l.recMu.Lock()
	defer l.recMu.Unlock()
	r := l.recs[id]
	return r != nil && r.sessionID != 0
}

// GameFolders are the setups and telemetry folders of every game: the backup folder may never be in one.
func (l *Library) GameFolders() []string {
	var out []string
	st := l.Settings()
	for _, g := range l.games {
		out = append(out, l.folderOf(g.ID()), st.GameOrDefault(g.ID()).Folder, st.GameOrDefault(g.ID()).TelemetryFolder)
		if tf, ok := g.(game.TelemetryFolder); ok {
			out = append(out, tf.TelemetryFolder())
		}
	}
	return out
}
