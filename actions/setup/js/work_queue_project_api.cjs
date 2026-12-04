// @ts-check
"use strict";

// Thin GraphQL wrappers for a work queue pool's GitHub Projects v2 board.

// Projects of the repository inspected when looking for a pool's board.
const PROJECT_PAGES = 3;
const LOOKUP_BATCH = 100;

const BOARD_FIELDS = `id number title closed viewerCanUpdate field(name: "Status") { ... on ProjectV2SingleSelectField { id options { id name color description } } }`;

// Status columns in board order; an `alias` option (GitHub's default template) is renamed in place.
const COLUMNS = [
  { key: "pending", name: "Pending", alias: "Todo", color: "GRAY" },
  { key: "running", name: "Running", alias: "In Progress", color: "YELLOW" },
  { key: "done", name: "Done", alias: undefined, color: "GREEN" },
  { key: "cancelled", name: "Cancelled", alias: undefined, color: "RED" },
];

/**
 * @typedef {{id: string, name: string, color: string, description: string}} StatusOption
 * @typedef {{pending?: string, running?: string, done?: string, cancelled?: string}} BoardColumns
 * @typedef {{id: string, number: number, title: string, canUpdate: boolean, fieldId: string | null, options: StatusOption[], columns: BoardColumns}} Board
 * @typedef {{id: string, isArchived: boolean, projectId: string | null, draftId: string | null}} BoardItem
 */

/** @param {string} value */
function lower(value) {
  return String(value).toLowerCase();
}

/** @param {StatusOption[]} options @returns {BoardColumns} */
function columnsOf(options) {
  /** @type {Record<string, string>} */
  const columns = {};
  for (const column of COLUMNS) {
    const option = options.find(candidate => lower(candidate.name) === lower(column.name));
    if (option) columns[column.key] = option.id;
  }
  return columns;
}

/** @param {any} node @returns {Board} */
function toBoard(node) {
  const field = node.field && typeof node.field.id === "string" ? node.field : null;
  const options = field ? field.options.map(({ id, name, color, description }) => ({ id, name, color, description: description ?? "" })) : [];
  return { id: node.id, number: node.number, title: node.title, canUpdate: node.viewerCanUpdate === true, fieldId: field ? field.id : null, options, columns: columnsOf(options) };
}

/**
 * Node IDs of the repository and its owner (job token).
 * @param {any} githubClient @param {{owner: string, repo: string}} repo
 * @returns {Promise<{repositoryId: string, ownerId: string}>}
 */
async function repositoryNodes(githubClient, repo) {
  const data = await githubClient.graphql("query($owner: String!, $name: String!) { repository(owner: $owner, name: $name) { id owner { id } } }", { owner: repo.owner, name: repo.repo });
  return { repositoryId: data.repository.id, ownerId: data.repository.owner.id };
}

/**
 * The open project linked to the repository whose title is exactly `title` (lowest number), or null.
 * @param {any} projectClient @param {{owner: string, repo: string}} repo @param {string} title
 * @returns {Promise<Board | null>}
 */
async function findBoard(projectClient, repo, title) {
  const query = `query($owner: String!, $name: String!, $after: String) { repository(owner: $owner, name: $name) { projectsV2(first: 100, after: $after) { pageInfo { hasNextPage endCursor } nodes { ${BOARD_FIELDS} } } } }`;
  /** @type {any} */
  let found = null;
  let after = null;
  for (let page = 0; page < PROJECT_PAGES; page++) {
    const data = await projectClient.graphql(query, { owner: repo.owner, name: repo.repo, after });
    const projects = data?.repository?.projectsV2;
    for (const node of projects?.nodes ?? []) {
      if (node && !node.closed && node.title === title && (!found || node.number < found.number)) found = node;
    }
    if (!projects?.pageInfo?.hasNextPage) break;
    after = projects.pageInfo.endCursor;
  }
  return found ? toBoard(found) : null;
}

/**
 * Create a project linked to the repository plus a Board view. A rejected view is a warning.
 * @param {any} projectClient @param {{ownerId: string, repositoryId: string, title: string}} input
 * @returns {Promise<{board: Board, warning?: string}>}
 */
async function createBoard(projectClient, { ownerId, repositoryId, title }) {
  const data = await projectClient.graphql(`mutation($input: CreateProjectV2Input!) { createProjectV2(input: $input) { projectV2 { ${BOARD_FIELDS} } } }`, { input: { ownerId, repositoryId, title } });
  const board = toBoard(data.createProjectV2.projectV2);
  try {
    await projectClient.graphql("mutation($input: CreateProjectV2ViewInput!) { createProjectV2View(input: $input) { projectV2View { id } } }", { input: { projectId: board.id, name: "Board", layout: "BOARD_LAYOUT" } });
    return { board };
  } catch (error) {
    return { board, warning: `Work queue project #${board.number}: the Board view could not be created (${error instanceof Error ? error.message : String(error)}); use the table view or add a Board view` };
  }
}

/**
 * Ensure the Status field carries Pending, Running, Done and Cancelled. Existing options are
 * re-sent with their id, color and description (an option without id is re-minted and loses
 * its item values); `Todo` and `In Progress` are renamed in place.
 * @param {any} projectClient @param {Board} board
 * @returns {Promise<Board>}
 */
async function ensureColumns(projectClient, board) {
  if (!board.fieldId) return board;
  /** @type {Array<{id?: string, name: string, color: string, description: string}>} */
  const options = board.options.map(option => ({ ...option }));
  let changed = false;
  for (const column of COLUMNS) {
    if (options.some(option => lower(option.name) === lower(column.name))) continue;
    const aliasName = column.alias;
    const alias = aliasName === undefined ? undefined : options.find(option => lower(option.name) === lower(aliasName));
    if (alias) alias.name = column.name;
    else options.push({ name: column.name, color: column.color, description: "" });
    changed = true;
  }
  if (!changed) return board;
  const data = await projectClient.graphql("mutation($input: UpdateProjectV2FieldInput!) { updateProjectV2Field(input: $input) { projectV2Field { ... on ProjectV2SingleSelectField { id options { id name color description } } } } }", {
    input: { fieldId: board.fieldId, singleSelectOptions: options },
  });
  const updated = data.updateProjectV2Field.projectV2Field.options.map(({ id, name, color, description }) => ({ id, name, color, description: description ?? "" }));
  return { ...board, options: updated, columns: columnsOf(updated) };
}

/**
 * Look up project items by node ID. A deleted item maps to null; GraphQL answers it with a
 * NOT_FOUND error beside partial data, which Octokit throws. Any other error propagates.
 * @param {any} projectClient @param {string[]} ids
 * @returns {Promise<Map<string, BoardItem | null>>}
 */
async function lookupItems(projectClient, ids) {
  /** @type {Map<string, BoardItem | null>} */
  const items = new Map();
  const query = "query($ids: [ID!]!) { nodes(ids: $ids) { ... on ProjectV2Item { id isArchived project { id } content { ... on DraftIssue { id } } } } }";
  for (let start = 0; start < ids.length; start += LOOKUP_BATCH) {
    const batch = ids.slice(start, start + LOOKUP_BATCH);
    /** @type {any[]} */
    let nodes;
    try {
      nodes = (await projectClient.graphql(query, { ids: batch })).nodes;
    } catch (error) {
      const errors = error?.errors;
      if (!Array.isArray(error?.data?.nodes) || !Array.isArray(errors) || !errors.length || !errors.every(entry => entry?.type === "NOT_FOUND")) throw error;
      nodes = error.data.nodes;
    }
    batch.forEach((id, index) => {
      const node = nodes[index];
      items.set(id, node ? { id, isArchived: node.isArchived === true, projectId: node.project?.id ?? null, draftId: node.content?.id ?? null } : null);
    });
  }
  return items;
}

/** @param {any} projectClient @param {Board} board @param {{title: string, body: string}} card @returns {Promise<{id: string}>} */
async function addCard(projectClient, board, { title, body }) {
  const data = await projectClient.graphql("mutation($input: AddProjectV2DraftIssueInput!) { addProjectV2DraftIssue(input: $input) { projectItem { id } } }", { input: { projectId: board.id, title, body } });
  return { id: data.addProjectV2DraftIssue.projectItem.id };
}

/** @param {any} projectClient @param {Board} board @param {string} itemId @param {string} optionId */
async function setStatus(projectClient, board, itemId, optionId) {
  await projectClient.graphql("mutation($input: UpdateProjectV2ItemFieldValueInput!) { updateProjectV2ItemFieldValue(input: $input) { projectV2Item { id } } }", {
    input: { projectId: board.id, itemId, fieldId: board.fieldId, value: { singleSelectOptionId: optionId } },
  });
}

/** @param {any} projectClient @param {string} draftId @param {string} body */
async function setCardBody(projectClient, draftId, body) {
  await projectClient.graphql("mutation($input: UpdateProjectV2DraftIssueInput!) { updateProjectV2DraftIssue(input: $input) { draftIssue { id } } }", { input: { draftIssueId: draftId, body } });
}

/** @param {any} projectClient @param {Board} board @param {string} itemId */
async function deleteCard(projectClient, board, itemId) {
  await projectClient.graphql("mutation($input: DeleteProjectV2ItemInput!) { deleteProjectV2Item(input: $input) { deletedItemId } }", { input: { projectId: board.id, itemId } });
}

module.exports = { COLUMNS, addCard, createBoard, deleteCard, ensureColumns, findBoard, lookupItems, repositoryNodes, setCardBody, setStatus };
