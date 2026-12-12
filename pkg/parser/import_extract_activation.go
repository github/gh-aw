package parser

// extractActivationFields extracts checkout settings from imported frontmatter.
func (acc *importAccumulator) extractActivationFields(fm map[string]any, item importQueueItem) {
	acc.extractCheckoutField(fm, item.fullPath)
}
