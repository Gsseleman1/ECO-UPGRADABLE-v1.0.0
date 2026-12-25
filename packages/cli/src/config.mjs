import fs from "node:fs";
import os from "node:os";
import path from "node:path";

export const DEFAULT_API_URL = "https://api.popdeploy.dev";

export function getConfigDir() {
  if (process.env.POPDEPLOY_CONFIG_DIR) {
    return process.env.POPDEPLOY_CONFIG_DIR;
  }
  const xdg = process.env.XDG_CONFIG_HOME;
  if (xdg) {
    return path.join(xdg, "popdeploy");
  }
  return path.join(os.homedir(), ".config", "popdeploy");
}

export function getConfigPath() {
  return path.join(getConfigDir(), "config.json");
}

export function loadConfig() {
  const cfgPath = getConfigPath();
  if (!fs.existsSync(cfgPath)) {
    return null;
  }
  const raw = fs.readFileSync(cfgPath, "utf8");
  const parsed = JSON.parse(raw);
  return {
    apiUrl: (parsed.apiUrl || DEFAULT_API_URL).replace(/\/+$/, ""),
    token: parsed.token || "",
    email: parsed.email || "",
    name: parsed.name || "",
  };
}

export function saveConfig(cfg) {
  const dir = getConfigDir();
  fs.mkdirSync(dir, { recursive: true, mode: 0o700 });
  const cfgPath = getConfigPath();
  const payload = JSON.stringify(
    {
      apiUrl: (cfg.apiUrl || DEFAULT_API_URL).replace(/\/+$/, ""),
      token: cfg.token,
      email: cfg.email || "",
      name: cfg.name || "",
      savedAt: new Date().toISOString(),
    },
    null,
    2
  ) + "\n";
  fs.writeFileSync(cfgPath, payload, { encoding: "utf8", mode: 0o600 });
  fs.chmodSync(cfgPath, 0o600);
  return cfgPath;
}
