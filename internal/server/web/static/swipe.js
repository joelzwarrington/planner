"use strict";

// onSwipe calls fn when a finger swipes across the page, with 1 for a swipe to the
// left, which goes to what's next, or -1 for one to the right, and the element that
// it started on.
function onSwipe(fn) {
  const edge = 24; // where swipes are the browser's, to go back or forward
  const distance = 60;
  const duration = 600; // in ms, as slower ones may be to select text
  let start = null;

  document.addEventListener("touchstart", (e) => {
    start = null;
    if (e.touches.length !== 1 || window.visualViewport?.scale > 1.01) return; // zooming, or moving around after that
    const { clientX: x, clientY: y } = e.touches[0];
    if (x < edge || x > window.innerWidth - edge) return;
    if (e.target.closest("input, select, textarea, dialog")) return;
    start = { x, y, time: e.timeStamp, target: e.target };
  }, { passive: true });

  document.addEventListener("touchcancel", () => (start = null));

  document.addEventListener("touchend", (e) => {
    if (!start) return;
    const { x, y, time, target } = start;
    start = null;
    const dx = e.changedTouches[0].clientX - x;
    const dy = e.changedTouches[0].clientY - y;
    if (Math.abs(dx) < distance || Math.abs(dx) < 2 * Math.abs(dy) || e.timeStamp - time > duration) return;
    if (!window.getSelection().isCollapsed) return;
    fn(dx < 0 ? 1 : -1, target);
  });
}
