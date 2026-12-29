import { createApp, defineAsyncComponent } from "vue";
import App from "./App.vue";
import "./ui/styles.css";

const example = import.meta.env.MODE === "example";
if (example) document.title = "PageHub · 交互示例";
const project = example && new URLSearchParams(location.search).get("project");
if (project) {
  const preview = defineAsyncComponent(() => import("../dev/ExampleProject.vue"));
  createApp(preview, { project }).mount("#app");
} else {
  createApp(App).mount("#app");
}
