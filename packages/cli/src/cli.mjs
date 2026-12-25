import fs from "node:fs";
import path from "node:path";
import readline from "node:readline/promises";
import { stdin as defaultStdin, stdout as defaultStdout, stderr as defaultStderr } from "node:process";
import { DEFAULT_API_URL, loadConfig, saveConfig } from "./config.mjs";
import { PopDeployClient } from "./client.mjs";

export const CLI_VERSION = "1.0.0";

const HELP_TEXT = `PopDeploy CLI v${CLI_VERSION} — Deploy apps, Postgres databases, and R2 storage from your terminal

Usage:
  popdeploy <command> [options]

Commands:
  login [--api <url>] [--token <popd_...>]   Authenticate with a Personal Access Token (saved with 0600 perms)
  whoami                                     Show the authenticated user and active API endpoint
  projects [--org <orgId>]                   List organizations and projects
  env pull --project <id> [--out .env.local] Pull project environment variable keys to a local file
  deploy --project <id> [--env production|preview] [--branch main]
                                             Trigger a deployment and print its live preview URL

Options:
  -h, --help                                 Show this help message
  -v, --version                              Print CLI version
`;

function parseFlags(args) {
  const positionals = [];
  const flags = {};
  for (let i = 0; i < args.length; i++) {
    const a = args[i];
    if (a === "-h" || a === "--help") {
      flags.help = true;
    } else if (a === "-v" || a === "--version") {
      flags.version = true;
    } else if (a.startsWith("--")) {
      const eq = a.indexOf("=");
      if (eq >= 0) {
        flags[a.slice(2, eq)] = a.slice(eq + 1);
      } else {
        const key = a.slice(2);
        const next = args[i + 1];
        if (next && !next.startsWith("-")) {
          flags[key] = next;
          i++;
        } else {
          flags[key] = true;
        }
      }
    } else {
      positionals.push(a);
    }
  }
  return { positionals, flags };
}

function requireAuth(flags) {
  const saved = loadConfig();
  const token = (typeof flags.token === "string" && flags.token) || process.env.POPDEPLOY_TOKEN || saved?.token || "";
  const apiUrl = (typeof flags.api === "string" && flags.api) || process.env.POPDEPLOY_API_URL || saved?.apiUrl || DEFAULT_API_URL;
  if (!token) {
    throw new Error("Not authenticated. Run 'popdeploy login --token popd_...' or set POPDEPLOY_TOKEN.");
  }
  return { apiUrl: apiUrl.replace(/\/+$/, ""), token, client: new PopDeployClient(apiUrl, token) };
}

export async function runCli(argv, io = {}) {
  const out = io.stdout || defaultStdout;
  const err = io.stderr || defaultStderr;
  const input = io.stdin || defaultStdin;

  const { positionals, flags } = parseFlags(argv);
  const cmd = positionals[0];

  if (flags.version || cmd === "version") {
    out.write("popdeploy/" + CLI_VERSION + "\n");
    return 0;
  }
  if (!cmd || flags.help || cmd === "help") {
    out.write(HELP_TEXT);
    return 0;
  }

  try {
    if (cmd === "login") {
      const apiUrl = ((typeof flags.api === "string" && flags.api) || process.env.POPDEPLOY_API_URL || DEFAULT_API_URL).replace(/\/+$/, "");
      let token = (typeof flags.token === "string" && flags.token) || process.env.POPDEPLOY_TOKEN || "";
      if (!token) {
        const rl = readline.createInterface({ input, output: out });
        try {
          token = (await rl.question("Enter PopDeploy Personal Access Token (popd_...): ")).trim();
        } finally {
          rl.close();
        }
      }
      if (!token) {
        err.write("Error: a Personal Access Token is required.\n");
        return 1;
      }
      const client = new PopDeployClient(apiUrl, token);
      const me = await client.me();
      const user = me.user || {};
      const cfgPath = saveConfig({
        apiUrl,
        token,
        email: user.email || "",
        name: user.name || "",
      });
      out.write(`Logged in as ${user.name || user.email || "user"} (${user.email || "unknown"})\n`);
      out.write(`API: ${apiUrl}\n`);
      out.write(`Credentials saved (0600): ${cfgPath}\n`);
      return 0;
    }

    if (cmd === "whoami") {
      const { apiUrl, client } = requireAuth(flags);
      const me = await client.me();
      const user = me.user || {};
      const memberships = Array.isArray(me.memberships) ? me.memberships : [];
      out.write(`User:  ${user.name || "—"} <${user.email || "—"}>\n`);
      out.write(`ID:    ${user.id || "—"}\n`);
      out.write(`API:   ${apiUrl}\n`);
      out.write(`Orgs:  ${memberships.length}\n`);
      return 0;
    }

    if (cmd === "projects") {
      const { client } = requireAuth(flags);
      let orgIds = [];
      if (typeof flags.org === "string" && flags.org) {
        orgIds = [{ id: flags.org, name: flags.org }];
      } else {
        const orgRes = await client.listOrgs();
        orgIds = Array.isArray(orgRes.organizations) ? orgRes.organizations : Array.isArray(orgRes.orgs) ? orgRes.orgs : [];
      }
      if (orgIds.length === 0) {
        out.write("No organizations found.\n");
        return 0;
      }
      let total = 0;
      for (const org of orgIds) {
        const projRes = await client.listProjects(org.id);
        const projects = Array.isArray(projRes.projects) ? projRes.projects : [];
        out.write(`\nOrganization: ${org.name || org.id} (${org.id})\n`);
        if (projects.length === 0) {
          out.write("  (no projects)\n");
          continue;
        }
        for (const p of projects) {
          total++;
          out.write(`  - ${p.id}  ${p.name}  [${p.slug || p.id}]  region=${p.region || "global"}\n`);
        }
      }
      out.write(`\nTotal projects: ${total}\n`);
      return 0;
    }

    if (cmd === "env" && positionals[1] === "pull") {
      const projectId = typeof flags.project === "string" ? flags.project : "";
      if (!projectId) {
        err.write("Error: --project <projectId> is required for 'popdeploy env pull'.\n");
        return 1;
      }
      const outFile = (typeof flags.out === "string" && flags.out) || ".env.local";
      const { client } = requireAuth(flags);
      const res = await client.listEnvVars(projectId);
      const vars = Array.isArray(res.env_vars) ? res.env_vars : Array.isArray(res.variables) ? res.variables : [];
      const lines = [
        `# PopDeploy environment manifest for project ${projectId}`,
        `# Pulled at ${new Date().toISOString()} — secret values remain AES-256-GCM encrypted in PopDeploy.`,
        "",
      ];
      for (const v of vars) {
        const key = v.key || v.name || "UNKNOWN";
        const envScope = v.environment || "all";
        const isSecret = Boolean(v.is_secret);
        const val = isSecret ? "" : (v.value ?? "");
        lines.push(`# environment=${envScope} secret=${isSecret}`);
        lines.push(`${key}=${val}`);
      }
      const resolved = path.resolve(outFile);
      fs.writeFileSync(resolved, lines.join("\n") + "\n", { encoding: "utf8", mode: 0o600 });
      out.write(`Wrote ${vars.length} environment variable key(s) to ${resolved}\n`);
      return 0;
    }

    if (cmd === "deploy") {
      const projectId = typeof flags.project === "string" ? flags.project : "";
      if (!projectId) {
        err.write("Error: --project <projectId> is required for 'popdeploy deploy'.\n");
        return 1;
      }
      const environment = (typeof flags.env === "string" && flags.env) || "production";
      const branch = (typeof flags.branch === "string" && flags.branch) || "main";
      const { client } = requireAuth(flags);
      const dep = await client.createDeployment(projectId, {
        environment,
        git_branch: branch,
        commit_message: (typeof flags.message === "string" && flags.message) || "CLI deployment via @popdeploy/cli",
      });
      const d = dep.deployment || dep;
      out.write(`Deployment triggered!\n`);
      out.write(`  ID:          ${d.id || "—"}\n`);
      out.write(`  Environment: ${d.environment || environment}\n`);
      out.write(`  Status:      ${d.status || "queued"}\n`);
      if (d.url || d.preview_url) {
        out.write(`  URL:         ${d.url || d.preview_url}\n`);
      }
      return 0;
    }

    err.write(`Unknown command: ${cmd}\nRun 'popdeploy --help' for usage.\n`);
    return 1;
  } catch (e) {
    err.write(`Error: ${e instanceof Error ? e.message : String(e)}\n`);
    return 1;
  }
}
