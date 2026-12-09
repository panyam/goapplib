// The stylesheet a live example app gets at /static/css/tailwind.css (#147): every class in goapplib's
// templates and the examples' templates. goapplib's BasePage switches dark mode with a class.
module.exports = {
  darkMode: "class",
  content: ["../templates/**/*.html", "examples/*/templates/**/*.html"],
};
