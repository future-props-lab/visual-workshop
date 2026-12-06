import config from "./card-deletion-go.playwright.config.mjs";
var stdin_default = { ...config, use: { ...config.use, baseURL: "http://127.0.0.1:19760" } };
export {
  stdin_default as default
};
