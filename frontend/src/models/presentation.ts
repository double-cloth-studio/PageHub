// 配置中的路径始终相对站点根目录，渲染时才换算为 Pages 所在的子目录。
export function assetUrl(path: string) {
  return path.startsWith("/assets/") ? import.meta.env.BASE_URL + path.slice(1) : path;
}

export const imagePrefix = "/_pagehub/api/portal/images/";
export interface ImageUpload {
  appId?: string;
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
    githubUrl: string;
  };
  projects: DisplayProject[];
}
export const defaultPresentation: Presentation = {
  schemaVersion: 1,
  revision: 0,
  profile: {
    name: "Double Cloth",
    signature: "Build. Explore. Create.",
    avatarPath: "/assets/avatar.webp",
    githubUrl: "https://github.com/double-cloth-studio",
  },
  projects: [],
};
