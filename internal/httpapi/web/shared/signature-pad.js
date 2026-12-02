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
  // 笔锋参数（CSS px / ms）。速度与线宽各做 EMA 平滑，采样点等距盖章；
  // 起笔/收笔按路径距离渐细，抬笔时整笔重绘收笔，避免快划末端的粗细断层。
  var SPEED_REF = 1.1;
  var SPEED_EMA_ALPHA = 0.25;
  var WIDTH_EMA_ALPHA = 0.2;
  var TAPER_START_CSS = 10;
  var TAPER_END_CSS = 16;
  var STAMP_STEP_CSS = 0.6;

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
    // 笔锋状态：整笔采样点（设备 px + CSS 线宽 + 累计路径距离）与平滑量。
    var stroke = null;
    var lastPoint = null;
    var lastTime = 0;
    var speedEMA = 0;
    var widthEMA = 0;
    // 已完成笔画的离屏快照：新笔落笔前把画布内容存下，抬笔整笔重绘时先
    // 贴回快照再收当前笔；多笔签名逐笔累积，第二笔不会抹掉第一笔。
    var bgCanvas = null;

    function padPoint(e) {
      var r = canvas.getBoundingClientRect();
      return {
        x: (e.clientX - r.left) * canvas.width / r.width,
        y: (e.clientY - r.top) * canvas.height / r.height
      };
    }

    function resetStroke() {
      drawing = false;
      stroke = null;
      lastPoint = null;
      speedEMA = 0;
      widthEMA = 0;
    }

    function clearPadSurface() {
      ctx.clearRect(0, 0, canvas.width, canvas.height);
      bgCanvas = null;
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
      // 笔迹全部由圆点盖章组成，只需填充色。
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

    function smoothstep(t) {
      if (t <= 0) return 0;
      if (t >= 1) return 1;
      return t * t * (3 - 2 * t);
    }

    // 真实压感（笔/触控，且不是鼠标默认的 0.5）时按压力缩放线宽。
    function pressureFactor(e) {
      var pressure = e && typeof e.pressure === "number" ? e.pressure : 0;
      if (pressure > 0 && pressure !== 0.5) return 0.75 + 0.5 * pressure;
      return 1;
    }

    // 速度 → 线宽（CSS px）：慢粗快细 6.5 → 3.5，clamp 2.5–9。
    function widthForSpeed(speed, e) {
      var t = smoothstep(speed / SPEED_REF);
      var css = (6.5 - 3.0 * t) * pressureFactor(e);
      return Math.max(2.5, Math.min(9, css));
    }

    // 起笔前 TAPER_START_CSS 距离内从 35% 平滑渐入。
    function taperStart(distCss) {
      return 0.35 + 0.65 * smoothstep(distCss / TAPER_START_CSS);
    }

    // 收笔剩余 TAPER_END_CSS 距离内平滑收到 ~30%，末端是圆头。
    function taperEnd(remainingCss) {
      return 0.3 + 0.7 * smoothstep(remainingCss / TAPER_END_CSS);
    }

    // 圆点盖章：相邻圆重叠成连续笔迹，段与段之间没有台阶与方向折角。
    function stampDot(x, y, wCss, startFactor, endFactor) {
      var r = wCss * padScale * startFactor * endFactor / 2;
      if (r < 0.25) return;
      ctx.beginPath();
      ctx.arc(x, y, r, 0, Math.PI * 2);
      ctx.fill();
    }

    // 等距重采样一段：固定设备步长插值采样，线宽在两端平滑值之间线性过渡。
    function stampSegment(a, b, withStartTaper, withEndTaper) {
      var dx = b.x - a.x;
      var dy = b.y - a.y;
      var len = Math.sqrt(dx * dx + dy * dy);
      var step = Math.max(1, padScale * STAMP_STEP_CSS);
      var count = Math.max(1, Math.ceil(len / step));
      var totalDist = stroke ? stroke.dist : b.dist;
      for (var i = 1; i <= count; i++) {
        var t = i / count;
        var w = a.w + (b.w - a.w) * t;
        var dist = a.dist + (b.dist - a.dist) * t;
        var sf = withStartTaper ? taperStart(dist) : 1;
        var ef = withEndTaper ? taperEnd(totalDist - dist) : 1;
        stampDot(a.x + dx * t, a.y + dy * t, w, sf, ef);
      }
    }

    function pointInCanvas(p) {
      if (!isFinite(p.x) || !isFinite(p.y)) return false;
      var margin = padScale * 2;
      return p.x >= -margin && p.y >= -margin &&
        p.x <= canvas.width + margin && p.y <= canvas.height + margin;
    }

    function coalescedOf(e) {
      if (e && typeof e.getCoalescedEvents === "function") {
        try {
          var list = e.getCoalescedEvents();
          if (list && list.length) return list;
        } catch (_) { /* 旧 WebView 不支持时退回单个事件 */ }
      }
      return [e];
    }

    // 新笔落笔前快照当前画布：此后实时盖章与抬笔整笔重绘都只作用于当前笔，
    // 已完成笔画保留在离屏快照里。
    function snapshotBackground() {
      if (!bgCanvas) bgCanvas = document.createElement("canvas");
      if (bgCanvas.width !== canvas.width || bgCanvas.height !== canvas.height) {
        bgCanvas.width = canvas.width;
        bgCanvas.height = canvas.height;
      }
      var g = bgCanvas.getContext("2d");
      g.clearRect(0, 0, bgCanvas.width, bgCanvas.height);
      g.drawImage(canvas, 0, 0);
    }

    function startStroke(e) {
      var p = padPoint(e);
      var t = e.timeStamp || Date.now();
      speedEMA = 0;
      widthEMA = widthForSpeed(0, e);
      lastTime = t;
      snapshotBackground();
      stroke = { points: [], dist: 0 };
      lastPoint = { x: p.x, y: p.y, t: t, w: widthEMA, dist: 0 };
      stroke.points.push(lastPoint);
      stampDot(p.x, p.y, widthEMA, taperStart(0), 1);
      drawing = true;
    }

    function appendSample(e) {
      if (!drawing || !stroke) return;
      if (!e || typeof e.clientX !== "number" || typeof e.clientY !== "number") return;
      var p = padPoint(e);
      if (!pointInCanvas(p)) return;
      var dx = p.x - lastPoint.x;
      var dy = p.y - lastPoint.y;
      var dist = Math.sqrt(dx * dx + dy * dy);
      var t = e.timeStamp || Date.now();
      var dt = t - lastTime;
      if (dt < 1) dt = 1;
      // 同一位置的重复事件（含无位移的合并采样）不产生新笔画点。
      if (dist < 0.01 && dt < 8) return;
      var speed = (dist / padScale) / dt;
      speedEMA += (speed - speedEMA) * SPEED_EMA_ALPHA;
      widthEMA += (widthForSpeed(speedEMA, e) - widthEMA) * WIDTH_EMA_ALPHA;
      stroke.dist += dist / padScale;
      var point = { x: p.x, y: p.y, t: t, w: widthEMA, dist: stroke.dist };
      stroke.points.push(point);
      stampSegment(lastPoint, point, true, false);
      lastPoint = point;
      lastTime = t;
    }

    function appendEvent(e) {
      var list = coalescedOf(e);
      for (var i = 0; i < list.length; i++) appendSample(list[i]);
      var last = list[list.length - 1];
      if (!last || last.clientX !== e.clientX || last.clientY !== e.clientY) {
        appendSample(e);
      }
    }

    // 抬笔后整笔重绘：先贴回新笔落笔前的画布快照，再让当前笔的采样点单帧
    // 重画，对路径最后 TAPER_END_CSS 距离按剩余距离平滑收细；实时绘制仍走
    // 增量盖章。多笔签名只收当前笔的笔锋，之前完成的笔画原样保留。
    function redrawStroke() {
      if (!stroke || !stroke.points.length) return;
      var pts = stroke.points;
      ctx.clearRect(0, 0, canvas.width, canvas.height);
      if (bgCanvas) ctx.drawImage(bgCanvas, 0, 0);
      if (pts.length === 1) {
        // 单击落点：约 60% 线宽的小圆点。
        stampDot(pts[0].x, pts[0].y, pts[0].w, 0.6, 1);
        return;
      }
      stampDot(pts[0].x, pts[0].y, pts[0].w, taperStart(0), taperEnd(stroke.dist));
      for (var i = 1; i < pts.length; i++) {
        stampSegment(pts[i - 1], pts[i], true, true);
      }
    }

    function down(e) {
      if (disabled || drawing) return;
      e.preventDefault();
      startStroke(e);
      confirmBtn.disabled = false;
      if (canvas.setPointerCapture) {
        try { canvas.setPointerCapture(e.pointerId); } catch (_) { /* ignore */ }
      }
    }

    function move(e) {
      if (!drawing) return;
      e.preventDefault();
      appendEvent(e);
    }

    function up(e) {
      if (!drawing) return;
      // 快划时 pointerup 位置常与最后一个 move 不同：先补上这一段再收笔。
      appendEvent(e);
      drawing = false;
      redrawStroke();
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
