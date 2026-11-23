package aistrat

// LoadModelOnly — загрузка обученной модели без старта фоновых горутин записи/
// переобучения (Open). Для офлайн-инструментов: грид, диагностика автонастройки.
func (s *AIStrategy) LoadModelOnly() error {
	view, err := readTrainingSnapshot(s.cfg)
	if err != nil {
		return err
	}
	raw, err := view.model()
	if err != nil {
		return err
	}
	return s.mdl.loadModelBytes(raw)
}
