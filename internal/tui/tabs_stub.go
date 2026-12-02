package tui

// Placeholder bodies for the Tokens and History tabs; B2 and B5 replace them.

func (m *model) historyContent(w int) []string {
	return []string{dim("Usage history charts will appear here."), dim("They are being built.")}
}

func (m *model) historyBody(w, bodyH int) []string {
	return m.scrollBody(tabHistory, w, bodyH, m.historyContent)
}
