package spokes

// Judged is how many jobs rejudge has judged (tests).
func (s *Service) Judged() int64 { return s.judged.Load() }
