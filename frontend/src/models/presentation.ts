import type { AppEntry } from "./app";

// 配置中的路径始终相对站点根目录，渲染时才换算为 Pages 所在的子目录。
export function assetUrl(path: string) {
  return path.startsWith("/assets/") ? import.meta.env.BASE_URL + path.slice(1) : path;
}

export const imagePrefix = "/_pagehub/api/portal/images/";
// 横向裁切的对齐位置，竖屏优先保留山峰、林线和海岸主体。
export const landscapeFocus: Record<string, number> = {
  "/assets/landscape.jpg": 0.5,
  "/assets/li-river.jpg": 0.66,
  "/assets/evergreen.jpg": 0.48,
  "/assets/sunrise.jpg": 0.5,
  "/assets/haystack.jpg": 0.75,
  "/assets/yosemite.jpg": 0.24,
  "/assets/yaquina.jpg": 0.83,
  "/assets/mesa-arch.jpg": 0.19,
};
export const defaultBackgrounds = Object.keys(landscapeFocus);
export const maxBackgrounds = 8;
export const maxProjects = 500;
export interface ImageUpload {
  appId?: string;
  background?: boolean;
  png: string;
}

export interface DisplayProject {
  id: string;
  appId: string;
  sourceType?: "app";
  descriptionOverride?: string;
  iconPath?: string;
  displayOrder: number;
  displayEnabled: boolean;
  titleOverride: string;
  keywords: string[];
}
export interface Presentation {
  schemaVersion: number;
  revision: number;
  profile: {
    name: string;
    signature: string;
    avatarPath: string;
    backgroundPaths?: string[];
    githubUrl: string;
  };
  projects: DisplayProject[];
}

// 在探测前合并展示配置，状态变化无需重复排序或复制整个清单。
export function portalEntries(entries: AppEntry[], settings: Presentation): AppEntry[] {
  const ready = entries.filter((app) => app.displayReady ?? app.offlineReady);
  if (!settings.revision) return ready;
  const byId = new Map(ready.map((app) => [app.id, app]));
  const visible: AppEntry[] = [];
  for (const project of [...settings.projects].sort((a, b) => a.displayOrder - b.displayOrder)) {
    if (!project.displayEnabled) continue;
    const app = byId.get(project.appId);
    if (!app) continue;
    visible.push({
      ...app,
      name: project.titleOverride || app.name,
      description: project.descriptionOverride || app.description,
      iconPath: project.iconPath || app.iconPath,
      keywords: project.keywords,
    });
  }
  return visible;
}

export const defaultPresentation: Presentation = {
  schemaVersion: 1,
  revision: 0,
  profile: {
    name: "PageHub",
    signature: "Explore. Build. Create.",
    avatarPath: "/assets/default-avatar.webp",
    backgroundPaths: [],
    githubUrl: "https://github.com",
  },
  projects: [],
};
