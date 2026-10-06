package aistrat

// LoadModelOnly — загрузка обученной модели без старта фоновых горутин записи/
// переобучения (Open). Для офлайн-инструментов: грид, диагностика автонастройки.
func (s *AIStrategy) LoadModelOnly() error {
	mp := s.modelPath()
	return s.mdl.LoadModel(mp)
}
