import { join } from "node:path";
import { pathToFileURL } from "node:url";
import { refreshSkill } from "../../../../.github/scripts/prepare_cracktro.mjs";

export const { repo, repoRoot } = await import(pathToFileURL(join(refreshSkill(), "refresh/repo.mjs")).href);
