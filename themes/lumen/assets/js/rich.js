/* Kernpad · Nova theme rich content
 * Renders KaTeX math ($...$, $$...$$, \(...\), \[...\]) and Mermaid
 * diagrams (```mermaid fenced blocks). Both libraries are served from
 * /themes/nova/assets/vendor, so this works offline and under the
 * `script-src 'self'` CSP with no CDN at runtime.
 *
 * Everything is guarded: a missing script or a broken diagram degrades to
 * the original markup instead of breaking the rest of the page.
 */
(function () {
  "use strict";

  var warned = {};

  function warn(message, err) {
    if (warned[message]) return;
    warned[message] = true;
    if (window.console && console.warn) {
      console.warn("[kernpad] " + message, err || "");
    }
  }

  // The theme follows the documentElement class / data-theme attribute.
  // (Nova ships light-only today, but other themes use either convention.)
  function isDark() {
    var el = document.documentElement;
    return !!el && (el.classList.contains("dark") || el.getAttribute("data-theme") === "dark");
  }

  // Content roots: .kp-content when the host page provides it, otherwise the
  // Markdown body container used by this theme (.prose).
  function contentRoots() {
    var roots = document.querySelectorAll(".kp-content");
    if (roots.length) return roots;
    return document.querySelectorAll(".prose");
  }

  // goldmark turns soft line breaks into <br>, which splits a multi-line
  // "$$ ... $$" block into several text nodes. auto-render only scans one text
  // node at a time, so those displays would never match. Collapse such a
  // paragraph (only when it is made of text and <br>) into a single text run.
  function collapseBrokenDisplayMath(root) {
    var candidates = root.querySelectorAll("p, li");
    Array.prototype.forEach.call(candidates, function (el) {
      if (!el.getElementsByTagName("br").length) return;
      var kids = el.childNodes;
      for (var i = 0; i < kids.length; i++) {
        var node = kids[i];
        if (node.nodeType === 1 && node.tagName !== "BR") return;
      }
      var text = el.textContent || "";
      var parts = text.split("$$");
      // A balanced number of $$ delimiters yields an odd number of parts.
      if (parts.length < 3 || parts.length % 2 === 0) return;
      el.textContent = text;
    });
  }

  function renderMath() {
    if (typeof window.renderMathInElement !== "function") {
      warn("KaTeX auto-render is not loaded; math left as plain text.");
      return;
    }
    var roots = contentRoots();
    if (!roots.length) return;
    var options = {
      delimiters: [
        { left: "$$", right: "$$", display: true },
        { left: "\\[", right: "\\]", display: true },
        { left: "$", right: "$", display: false },
        { left: "\\(", right: "\\)", display: false }
      ],
      // Never reinterpret code: fenced/indented blocks stay literal.
      ignoredTags: ["script", "noscript", "style", "textarea", "pre", "code", "option"],
      ignoredClasses: ["mermaid", "no-math", "katex"],
      throwOnError: false,
      errorColor: "#c02626"
    };
    Array.prototype.forEach.call(roots, function (root) {
      try {
        collapseBrokenDisplayMath(root);
        window.renderMathInElement(root, options);
      } catch (err) {
        warn("KaTeX failed to render math in this article.", err);
      }
    });
  }

  // Turn <pre><code class="language-mermaid"> into <div class="mermaid"> and
  // let Mermaid replace it with an SVG. On failure the original <pre> is put
  // back so the diagram source stays readable.
  function renderMermaid() {
    if (!window.mermaid || typeof window.mermaid.run !== "function") {
      warn("Mermaid is not loaded; diagrams left as code blocks.");
      return;
    }
    var roots = contentRoots();
    if (!roots.length) return;

    var blocks = [];
    Array.prototype.forEach.call(roots, function (root) {
      var codes = root.querySelectorAll("pre > code.language-mermaid");
      Array.prototype.forEach.call(codes, function (code) {
        var pre = code.parentNode;
        if (!pre || pre.tagName !== "PRE" || !pre.parentNode) return;
        var host = document.createElement("div");
        host.className = "mermaid";
        // textContent keeps the mermaid source inert as it moves into the div.
        host.textContent = (code.textContent || "").trim();
        pre.parentNode.replaceChild(host, pre);
        blocks.push({ host: host, pre: pre });
      });
    });
    if (!blocks.length) return;

    try {
      window.mermaid.initialize({
        startOnLoad: false,
        securityLevel: "strict",
        theme: isDark() ? "dark" : "default",
        // Render failures throw and keep the node text instead of injecting
        // an error graphic into the page body.
        suppressErrorRendering: true
      });
    } catch (err) {
      warn("Mermaid initialization failed; diagrams left as code blocks.", err);
      restoreBlocks(blocks);
      return;
    }

    function finish() {
      blocks.forEach(function (item) {
        if (item.host.querySelector("svg")) return;
        if (item.host.parentNode) {
          item.host.parentNode.replaceChild(item.pre, item.host);
        }
        warn("A Mermaid diagram could not be rendered; its source was kept.", item.pre.textContent);
      });
    }

    try {
      var pending = window.mermaid.run({ nodes: blocks.map(function (b) { return b.host; }), suppressErrors: true });
      if (pending && typeof pending.then === "function") {
        pending.then(finish, function (err) {
          warn("Mermaid rendering failed.", err);
          finish();
        });
      } else {
        finish();
      }
    } catch (err) {
      warn("Mermaid rendering failed; diagrams left as code blocks.", err);
      restoreBlocks(blocks);
    }
  }

  function restoreBlocks(blocks) {
    blocks.forEach(function (item) {
      if (item.host.parentNode) item.host.parentNode.replaceChild(item.pre, item.host);
    });
  }

  function boot() {
    try {
      renderMath();
    } catch (err) {
      warn("Math rendering was skipped.", err);
    }
    try {
      renderMermaid();
    } catch (err) {
      warn("Diagram rendering was skipped.", err);
    }
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", boot);
  } else {
    boot();
  }
})();
