import { api } from "./api.js";

const app = document.getElementById("app");
if (app) {
  app.dataset.ready = "boot";
}
export { api };
