import { defineAgent, standard } from "kitter";

export default defineAgent({
  apiVersion: 1,
  id: "rovodev",
  name: "Rovo Dev CLI",
  install: { project: ".rovodev/skills", global: "~/.rovodev/skills" },
  skills: standard.skills({
    roots(ctx) {
      // Rovo Dev gives user skills priority over project skills with the same name.
      const roots = standard.roots(ctx, { user: ["~/.rovodev/skills", "~/.agents/skills"] });
      if (!ctx.isGlobal) {
        roots.push(
          { path: ctx.path(".rovodev/skills", ctx.cwd), scope: "local" },
          { path: ctx.path(".agents/skills", ctx.cwd), scope: "local" },
        );
      }
      return roots;
    },
  }),
});
