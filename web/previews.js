import { post } from "./api.js";
import { node } from "./reader.js";

// Keep only a fixed-height placeholder outside the reader's viewport.
export function previews(view) {
  const slots = new Map();
  function release(el) {
    const slot = slots.get(el);
    slot.controller?.abort();
    slot.controller = null;
    el.replaceChildren();
  }
  async function load(el) {
    const slot = slots.get(el);
    const controller = new AbortController();
    slot.controller = controller;
    const { signal } = controller;
    el.textContent = "画像を読み込み中…";
    try {
      const blob = await post("/thumbnail", slot.request, signal);
      if (signal.aborted) return;
      const bitmap = await createImageBitmap(blob);
      try {
        if (signal.aborted) return;
        const canvas = node("canvas");
        canvas.width = bitmap.width;
        canvas.height = bitmap.height;
        canvas.setAttribute("role", "img");
        canvas.setAttribute("aria-label", slot.request.Path);
        canvas.getContext("2d").drawImage(bitmap, 0, 0);
        el.replaceChildren(canvas);
      } finally {
        bitmap.close();
      }
    } catch (err) {
      if (!signal.aborted) el.textContent = err.message;
    }
  }
  const observer = new IntersectionObserver(
    (entries) => {
      for (const { target, isIntersecting } of entries) {
        if (!slots.has(target)) continue;
        if (isIntersecting) load(target);
        else release(target);
      }
    },
    { root: view, rootMargin: "240px 0px" },
  );
  return {
    add(section, doc, exploration) {
      if (!doc.Preview) return;
      const el = node("div", null, "preview");
      section.append(el);
      slots.set(el, { request: { Path: doc.Path, Exploration: exploration } });
      observer.observe(el);
    },
    clear(keep) {
      for (const el of slots.keys()) {
        if (keep?.has(el.parentElement)) continue;
        observer.unobserve(el);
        release(el);
        el.remove();
        slots.delete(el);
      }
    },
  };
}
