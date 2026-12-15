// @ts-check

/**
 * Marker written in place of the framework-generated `<system>` block that is removed
 * from the analyzed workflow prompt before routing evaluation reads it.
 */
const SYSTEM_BLOCK_REMOVED_MARKER = "[gh-aw framework system prompt block removed before analysis]";

/**
 * Removes the leading framework-generated `<system>...</system>` block from an agent prompt.
 *
 * The block is trusted only because of its position: gh-aw always emits it as the very first
 * element of the generated prompt file. Any `<system>` markup appearing later in the file is
 * left untouched so that attacker-supplied lookalike blocks remain visible to the analysis.
 *
 * @param {string} content Prompt file content
 * @returns {string|null} The content without the leading system block, or null if there is none
 */
function stripFrameworkSystemBlock(content) {
  const openMatch = /^\s*<system(?:\s[^>]*)?>/i.exec(content);
  if (!openMatch) {
    return null;
  }
  const afterOpen = openMatch[0].length;
  const closeMatch = /<\/\s*system\s*>/i.exec(content.slice(afterOpen));
  if (!closeMatch) {
    return null;
  }
  const endIndex = afterOpen + closeMatch.index + closeMatch[0].length;
  return `${SYSTEM_BLOCK_REMOVED_MARKER}\n${content.slice(endIndex).replace(/^\s*\n/, "")}`;
}

module.exports = { stripFrameworkSystemBlock, SYSTEM_BLOCK_REMOVED_MARKER };
