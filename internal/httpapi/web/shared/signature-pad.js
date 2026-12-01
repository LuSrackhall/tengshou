/* 腾手共享手写签名板（嵌入式静态资产，无构建步骤）。
 *
 * 合同「扫码签名」页与档案「扫码录入」页共用这一份实现：页面只保留流程与
 * 文案骨架，绘制、全屏层、DPR 高清采集与笔锋全部在这里，一处修改两页生效。
 *
 * 用法：
 *   var pad = TengshouSignaturePad.mount({
 *     previewCanvas: document.getElementById("preview"),
 *     previewButton: document.getElementById("signBtn"), // 可省略，默认取预览画布的父 button
 *     hintEl: document.getElementById("padHint"),        // 预览提示，确认后隐藏
 *     ctaEl: document.getElementById("signCta"),         // 「手写签名 / 重新签名」
 *     onChange: function (signed) {}                     // 确认/清除后回调
 *   });
 *   pad.hasInk();     // 是否已有确认的签名
 *   pad.dataURL();    // 确认签名的 PNG dataURL（无签名时为空串）
 *   pad.setDisabled(true); // 提交中/过期时禁用入口并关闭全屏层
 */
(function (global) {
  "use strict";

  var INK = "#0a0a0a";
  var CTA_SIGN = "手写签名";
  var CTA_AGAIN = "重新签名";
  var MIN_REAL_WIDTH = 1200;
  var MAX_PIXELS = 10000000;

  function mount(options) {
    options = options || {};
    var previewCanvas = options.previewCanvas;
    if (!previewCanvas || !previewCanvas.getContext) {
      throw new Error("TengshouSignaturePad.mount 需要 previewCanvas");
    }
    var previewButton = options.previewButton || previewCanvas.closest("button") || previewCanvas;
    var hintEl = options.hintEl || null;
    var ctaEl = options.ctaEl || null;
    var onChange = typeof options.onChange === "function" ? options.onChange : function () {};

    // 全屏签名层由组件创建，页面不再复制一份画布与操作条。
    var layer = document.createElement("div");
    layer.id = options.fullscreenId || "signFullscreen";
    layer.className = "ts-sign-fullscreen";
    layer.hidden = true;
    layer.innerHTML =
      '<div class="ts-fs-head"><h2>手写签名</h2><p>请签在中间区域</p></div>' +
      '<div class="ts-fs-pad"><canvas id="' + (options.padId || "pad") +
      '" aria-label="手写签名区"></canvas></div>' +
      '<div class="ts-fs-actions">' +
      '<button type="button" data-role="clear">清除</button>' +
      '<button type="button" data-role="cancel">取消</button>' +
      '<button type="button" data-role="confirm" class="primary" disabled>确认签名</button>' +
      "</div>";
    document.body.appendChild(layer);

    var canvas = layer.querySelector("canvas");
    var clearBtn = layer.querySelector('[data-role="clear"]');
    var cancelBtn = layer.querySelector('[data-role="cancel"]');
    var confirmBtn = layer.querySelector('[data-role="confirm"]');
    var ctx = canvas.getContext("2d");
    var pctx = previewCanvas.getContext("2d");
    var PREVIEW_W = previewCanvas.width || 900;
    var PREVIEW_H = previewCanvas.height || 360;

    previewCanvas.classList.add("ts-sign-preview");

    var drawing = false;
    var disabled = false;
    var fullscreenOpen = false;
    var savedScrollY = 0;
    var signedCanvas = null;
    var padScale = 2;
    var last = null;
    var lastMid = null;
    var lastTime = 0;
    var lastX = 0;
    var lastY = 0;
    var curWidth = 0;

    function padPoint(e) {
      var r = canvas.getBoundingClientRect();
      return {
        x: (e.clientX - r.left) * canvas.width / r.width,
        y: (e.clientY - r.top) * canvas.height / r.height
      };
    }

    function resetStroke() {
      drawing = false;
      last = null;
      lastMid = null;
    }

    function clearPadSurface() {
      ctx.clearRect(0, 0, canvas.width, canvas.height);
      resetStroke();
    }

    // 全屏画布按 CSS 尺寸 × DPR（clamp 2–3）建立后备存储；同时保证提交 PNG
    // 实像素宽度 ≥1200，并压进服务端 12MP 上限内。
    function setupPad() {
      var rect = canvas.getBoundingClientRect();
      var cssW = Math.max(1, Math.round(rect.width));
      var cssH = Math.max(1, Math.round(rect.height));
      var dpr = window.devicePixelRatio || 1;
      var scale = Math.min(3, Math.max(2, dpr));
      if (cssW * scale < MIN_REAL_WIDTH) scale = MIN_REAL_WIDTH / cssW;
      var budget = Math.sqrt(MAX_PIXELS / (cssW * cssH));
      if (scale > budget) scale = budget;
      padScale = scale;
      canvas.width = Math.max(120, Math.round(cssW * scale));
      canvas.height = Math.max(60, Math.round(cssH * scale));
      ctx = canvas.getContext("2d");
      ctx.lineCap = "round";
      ctx.lineJoin = "round";
      ctx.strokeStyle = INK;
      ctx.fillStyle = INK;
      clearPadSurface();
    }

    // 与电脑端归一化一致：预览只显示笔画包围盒（含少量留白）。
    function inkBounds(src) {
      var g = src.getContext("2d");
      var w = src.width;
      var h = src.height;
      var data = g.getImageData(0, 0, w, h).data;
      var minX = w;
      var minY = h;
      var maxX = -1;
      var maxY = -1;
      for (var y = 0; y < h; y++) {
        var row = y * w * 4;
        for (var x = 0; x < w; x++) {
          if (data[row + x * 4 + 3] > 8) {
            if (x < minX) minX = x;
            if (x > maxX) maxX = x;
            if (y < minY) minY = y;
            if (y > maxY) maxY = y;
          }
        }
      }
      if (maxX < minX || maxY < minY) return null;
      return { x: minX, y: minY, w: maxX - minX + 1, h: maxY - minY + 1 };
    }

    function setPreviewState(hasInk) {
      if (previewButton && previewButton.classList) {
        if (hasInk) previewButton.classList.add("signed");
        else previewButton.classList.remove("signed");
      }
      if (hintEl) hintEl.style.display = hasInk ? "none" : "";
      if (ctaEl) ctaEl.textContent = hasInk ? CTA_AGAIN : CTA_SIGN;
    }

    function renderPreview() {
      pctx.clearRect(0, 0, PREVIEW_W, PREVIEW_H);
      var bounds = signedCanvas ? inkBounds(signedCanvas) : null;
      if (!bounds) {
        setPreviewState(false);
        return;
      }
      var margin = Math.round(Math.min(bounds.w, bounds.h) * 0.08) + 2;
      var sx = Math.max(0, bounds.x - margin);
      var sy = Math.max(0, bounds.y - margin);
      var sw = Math.min(signedCanvas.width, bounds.x + bounds.w + margin) - sx;
      var sh = Math.min(signedCanvas.height, bounds.y + bounds.h + margin) - sy;
      var scale = Math.min(PREVIEW_W / sw, PREVIEW_H / sh);
      var dw = Math.max(1, Math.round(sw * scale));
      var dh = Math.max(1, Math.round(sh * scale));
      pctx.imageSmoothingEnabled = true;
      pctx.drawImage(signedCanvas, sx, sy, sw, sh,
        Math.round((PREVIEW_W - dw) / 2), Math.round((PREVIEW_H - dh) / 2), dw, dh);
      setPreviewState(true);
    }

    function lockScroll() {
      savedScrollY = window.scrollY || window.pageYOffset || 0;
      document.body.style.top = (-savedScrollY) + "px";
      document.body.classList.add("ts-sign-locked");
    }

    function unlockScroll() {
      document.body.classList.remove("ts-sign-locked");
      document.body.style.top = "";
      window.scrollTo(0, savedScrollY);
    }

    function openPad() {
      if (disabled || fullscreenOpen) return;
      layer.hidden = false;
      fullscreenOpen = true;
      lockScroll();
      setupPad();
      confirmBtn.disabled = true;
      clearBtn.disabled = false;
    }

    function closePad() {
      if (!fullscreenOpen) return;
      fullscreenOpen = false;
      resetStroke();
      layer.hidden = true;
      unlockScroll();
    }

    function confirmPad() {
      if (!fullscreenOpen || confirmBtn.disabled) return;
      var snapshot = document.createElement("canvas");
      snapshot.width = canvas.width;
      snapshot.height = canvas.height;
      snapshot.getContext("2d").drawImage(canvas, 0, 0);
      signedCanvas = snapshot;
      closePad();
      renderPreview();
      onChange(true);
    }

    function targetWidth(e, speed) {
      // 慢粗快细：6.5 → 3.5 CSS px（5 ± 1.5），有真实压感时再按压力缩放。
      var t = Math.min(1, Math.max(0, speed / 1.1));
      var css = 6.5 - 3.0 * t;
      var pressure = typeof e.pressure === "number" ? e.pressure : 0;
      if (pressure > 0 && pressure !== 0.5) {
        css *= 0.75 + 0.5 * pressure;
      }
      return Math.max(2.5, Math.min(9, css)) * padScale;
    }

    function down(e) {
      if (disabled) return;
      e.preventDefault();
      drawing = true;
      var p = padPoint(e);
      last = p;
      lastMid = p;
      lastTime = e.timeStamp || Date.now();
      lastX = e.clientX;
      lastY = e.clientY;
      // 起笔渐细：从约 60% 线宽起笔。
      curWidth = targetWidth(e, 0) * 0.6;
      ctx.beginPath();
      ctx.arc(p.x, p.y, curWidth / 2, 0, Math.PI * 2);
      ctx.fill();
      confirmBtn.disabled = false;
      if (canvas.setPointerCapture) {
        try { canvas.setPointerCapture(e.pointerId); } catch (_) { /* ignore */ }
      }
    }

    function move(e) {
      if (!drawing) return;
      e.preventDefault();
      var p = padPoint(e);
      var now = e.timeStamp || Date.now();
      var dt = Math.max(1, now - lastTime);
      var dx = e.clientX - lastX;
      var dy = e.clientY - lastY;
      var speed = Math.sqrt(dx * dx + dy * dy) / dt;
      curWidth += (targetWidth(e, speed) - curWidth) * 0.5;
      var mid = { x: (last.x + p.x) / 2, y: (last.y + p.y) / 2 };
      ctx.lineWidth = curWidth;
      ctx.beginPath();
      ctx.moveTo(lastMid.x, lastMid.y);
      ctx.quadraticCurveTo(last.x, last.y, mid.x, mid.y);
      ctx.stroke();
      last = p;
      lastMid = mid;
      lastTime = now;
      lastX = e.clientX;
      lastY = e.clientY;
    }

    function up(e) {
      if (!drawing) return;
      drawing = false;
      if (last && lastMid) {
        // 收笔渐细：最后一段收窄到约 45%。
        ctx.lineWidth = Math.max(1.5 * padScale, curWidth * 0.45);
        ctx.beginPath();
        ctx.moveTo(lastMid.x, lastMid.y);
        ctx.lineTo(last.x, last.y);
        ctx.stroke();
      }
      if (e && e.pointerId !== undefined && canvas.releasePointerCapture) {
        try { canvas.releasePointerCapture(e.pointerId); } catch (_) { /* ignore */ }
      }
    }

    previewButton.addEventListener("click", openPad);
    confirmBtn.addEventListener("click", confirmPad);
    cancelBtn.addEventListener("click", closePad);
    clearBtn.addEventListener("click", function () {
      if (disabled) return;
      clearPadSurface();
      confirmBtn.disabled = true;
    });
    canvas.addEventListener("pointerdown", down);
    canvas.addEventListener("pointermove", move);
    canvas.addEventListener("pointerup", up);
    canvas.addEventListener("pointercancel", up);
    canvas.addEventListener("pointerleave", up);

    renderPreview();

    return {
      open: openPad,
      close: closePad,
      clear: function () {
        if (!signedCanvas) return;
        signedCanvas = null;
        renderPreview();
        onChange(false);
      },
      hasInk: function () { return !!signedCanvas; },
      dataURL: function () { return signedCanvas ? signedCanvas.toDataURL("image/png") : ""; },
      setDisabled: function (value) {
        disabled = !!value;
        if (previewButton && "disabled" in previewButton) previewButton.disabled = disabled;
        if (disabled) closePad();
      }
    };
  }

  global.TengshouSignaturePad = { mount: mount };
})(window);
