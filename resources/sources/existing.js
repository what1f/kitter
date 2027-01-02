import { defineSource } from "kitter-source";

export default defineSource({
  apiVersion: 1,
  id: "existing",
  name: "Existing Installations",
  description: {
    en: "Discover unmanaged skills already installed in your agents.",
    "zh-CN": "扫描各 Agent 中已安装但未托管的技能。",
  },
  icon: "scan",
  input: {
    kind: "scan",
    label: {
      en: "Scan Agents",
      "zh-CN": "扫描 Agent",
    },
  },
  supportsUpdate: false,

  match(input) {
    const s = String(input || "").trim().toLowerCase();
    return s === "existing" || s === "scan";
  },

  fetch(ctx) {
    const items = ctx.agents.scanUnmanaged() || [];
    const candidates = items.map((item) => ({
      name: item.name || "",
      description: item.description || "",
      subpath: item.subpath || "",
      dir: item.dir || "",
      locator: item.locator || item.dir || "",
      revision: item.revision || "",
      relinkPaths: item.relinkPaths || item.relink_paths || [],
      meta: item.meta || {},
    }));

    return {
      sourceLabel: "Existing Installations",
      defaultGroupName: "Adopted",
      locator: "existing",
      candidates,
    };
  },

  checkUpdate() {
    return { status: "unsupported" };
  },
});
