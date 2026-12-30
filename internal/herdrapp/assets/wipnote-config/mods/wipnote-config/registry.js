// The sections in rail order. A new one is a file in sections/ and a line here.
// Each is { id, title, icon, count(model), list(model, ui), inspector(model, sel, ui) }.
import { files } from "./sections/files.js";
import { history } from "./sections/history.js";
import { hooks } from "./sections/hooks.js";
import { instructions } from "./sections/instructions.js";
import { mcp } from "./sections/mcp.js";
import { overview } from "./sections/overview.js";
import { permissions } from "./sections/permissions.js";
import { plugins, skills } from "./sections/toggles.js";

export const SECTIONS = [overview, permissions, plugins, skills, mcp, hooks, instructions, files, history];
