package river

// StageLivestockMigration upgrades a reconciled V10 snapshot only. Never
// mutate the source, grant any production, or age the existing herd before
// migration. The caller must publish via the observed CAS and backup.
// V1–V9 still use StageRealtimeMigration first; its V10 contract stays intact.
func (s *State) StageLivestockMigration() (*State, error) {
	if s == nil || s.Version != RealtimeSaveVersion || s.Realtime == nil || s.RealtimeRules == nil {
		return nil, ErrRealtimeState
	}
	staged, err := detachedRealtimeState(s)
	if err != nil {
		return nil, err
	}
	if err = staged.InitializeLivestockLifecycle(); err != nil {
		return nil, err
	}
	staged.LivestockLifecycle = true
	staged.Version = LivestockSaveVersion
	if err = staged.ValidateLoaded(); err != nil {
		return nil, err
	}
	return staged, nil
}
