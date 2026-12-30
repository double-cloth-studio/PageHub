import { kindLabels, stateIcons, stateLabels, type AppEntry, type AppState } from "../../models/app";

export const icons = {
  static: "site", image: "box", compose: "layers", external: "external",
  "external-compose": "network", node: "npm", "managed-static": "github", "managed-compose": "github",
};
export const applicationTypes = {
  ...kindLabels,
  node: "Node.js · npm",
  "managed-static": "Git 托管静态站点",
  "managed-compose": "Git 托管 Compose",
};
export type ApplicationType = keyof typeof applicationTypes;
export const typeOptions = Object.entries(applicationTypes).map(([value, title]) => ({
  value, title, icon: icons[value as ApplicationType],
}));
export const states = [
  { title: "全部状态", value: "all", icon: "filter" },
  ...Object.entries(stateLabels).map(([value, title]) => ({ value, title, icon: stateIcons[value as AppState] })),
];
export const operations = ["start", "stop", "restart"] as const;
export type Operation = (typeof operations)[number];

export function appType(app: AppEntry): ApplicationType {
  if (app.managed) return app.kind === "static" ? "managed-static" : "managed-compose";
  return app.driver === "node" ? "node" : app.kind;
}
