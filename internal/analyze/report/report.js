// Draws the charts of report.html from the JSON block (id report-data). No network API, no HTML strings:
// elements are made with the DOM and text is set with textContent. uPlot comes inlined before this script.
(function () {
  "use strict";

  var data = JSON.parse(document.getElementById("report-data").textContent);
  var MEASURED = "#b3261e";
  var MODEL = "#1a56a0";
  var CURVE = "#5f6368";
  var DOWN = "#e8710a";
  var MODEL_DOWN = "#6b9bd6";
  var FAINT_MEASURED = "rgba(179, 38, 30, 0.18)";
  var FAINT_MODEL = "rgba(26, 86, 160, 0.18)";
  var BANDS = ["#7b1fa2", "#00897b", "#f9a825", "#c62828"];
  var WIDTH = 720;
  var charts = {};

  function noPath() {
    return null;
  }

  // The measured series are points, the model a line, the steady-state curve a dashed line.
  function mainSeries(p) {
    var series = [
      { label: p.xlabel },
      { label: "measured", stroke: MEASURED, fill: MEASURED, width: 0, paths: noPath, points: { show: true, size: 6, fill: MEASURED, stroke: MEASURED } },
      { label: "model", stroke: MODEL, width: 2, spanGaps: false, points: { show: false } },
    ];
    if (p.curve) {
      series.push({ label: "steady curve", stroke: CURVE, width: 1, dash: [4, 4], spanGaps: false, points: { show: false } });
    }
    return series;
  }

  function mainData(p) {
    var cols = [p.x, p.measured, p.model];
    if (p.curve) {
      cols.push(p.curve);
    }
    return cols;
  }

  function drawPlot(p) {
    var chart = document.querySelector('.chart[data-plot="' + p.id + '"]');
    if (!chart) {
      return;
    }
    charts[p.id] = new uPlot({
      width: WIDTH,
      height: 280,
      scales: { x: { time: false } },
      axes: [{ label: p.xlabel }, { label: p.ylabel, size: 70 }],
      series: mainSeries(p),
    }, mainData(p), chart);
  }

  function pointSeries(label, color, open) {
    return { label: label, stroke: color, fill: color, width: 0, paths: noPath,
      points: { show: true, size: 7, width: 2, fill: open ? "#fff" : color, stroke: color } };
  }

  function lineSeries(label, color, width, dash) {
    var s = { label: label, stroke: color, width: width, spanGaps: true, points: { show: false } };
    if (dash) {
      s.dash = dash;
    }
    return s;
  }

  // The steady curve: measured end-of-dwell points per direction, the model's two curves as lines.
  function drawSteady(p) {
    var el = document.querySelector('.chart[data-steady="' + p.id + '"]');
    if (!el) {
      return;
    }
    new uPlot({
      width: WIDTH,
      height: 320,
      scales: { x: { time: false } },
      axes: [{ label: "duty" }, { label: "rpm", size: 70 }],
      series: [
        { label: "duty" },
        pointSeries("measured up", MEASURED, false),
        pointSeries("measured down", DOWN, false),
        lineSeries("model curve.up", MODEL, 2),
        lineSeries("model curve.down", MODEL_DOWN, 2, [6, 4]),
      ],
    }, [p.x, p.up, p.down, p.curve_up, p.curve_down], el);
  }

  // The superimposed steps: one faint line per step and side, the two means bold on top.
  function drawSteps(p) {
    var el = document.querySelector('.chart[data-steps="' + p.id + '"]');
    if (!el) {
      return;
    }
    var series = [{ label: "s since command" }];
    var cols = [p.x];
    p.measured.forEach(function (ys, i) {
      series.push(lineSeries("measured " + (i + 1), FAINT_MEASURED, 1));
      cols.push(ys);
    });
    p.model.forEach(function (ys, i) {
      series.push(lineSeries("model " + (i + 1), FAINT_MODEL, 1));
      cols.push(ys);
    });
    series.push(lineSeries("mean measured", MEASURED, 3));
    cols.push(p.mean_measured);
    series.push(lineSeries("mean model", MODEL, 3));
    cols.push(p.mean_model);
    new uPlot({
      width: WIDTH,
      height: 320,
      legend: { show: false },
      scales: { x: { time: false } },
      axes: [{ label: "seconds since the command" }, { label: "normalised response", size: 70 }],
      series: series,
    }, cols, el);
  }

  // The response times: per start-rpm band a measured (filled) and a model (open) point series, on the
  // shared x of step sizes; a point is null in every band but its own.
  function drawResp(p) {
    document.querySelectorAll('.chart[data-resp="' + p.id + '"]').forEach(function (el) {
      var level = el.getAttribute("data-level");
      var meas = p[level];
      var mod = p[level + "_model"];
      var series = [{ label: "step size (rpm)" }];
      var cols = [p.size];
      p.bands.forEach(function (label, b) {
        var color = BANDS[b % BANDS.length];
        var pick = function (src) {
          return src.map(function (v, i) {
            return p.band[i] === b ? v : null;
          });
        };
        series.push(pointSeries(label + ", measured", color, false));
        cols.push(pick(meas));
        series.push(pointSeries(label + ", model", color, true));
        cols.push(pick(mod));
      });
      new uPlot({
        width: WIDTH,
        height: 300,
        scales: { x: { time: false } },
        axes: [{ label: "step size (rpm)" }, { label: level + " (s)", size: 70 }],
        series: series,
      }, cols, el);
    });
  }

  // A worst-segments link zooms the whole-recording plot to the segment, with 5 s either side.
  function wireZoom() {
    document.querySelectorAll("a.zoom").forEach(function (a) {
      a.addEventListener("click", function () {
        var u = charts[a.getAttribute("data-plot")];
        if (!u) {
          return;
        }
        var t0 = parseFloat(a.getAttribute("data-t0"));
        var t1 = parseFloat(a.getAttribute("data-t1"));
        u.setScale("x", { min: t0 - 5, max: t1 + 5 });
      });
    });
  }

  // The residual strip under a chart: measured minus model as points around a zero line, on the same x
  // and with the same axis width, so the two line up.
  function drawResidual(p) {
    var strip = document.querySelector('.resid[data-plot="' + p.id + '"]');
    if (!strip) {
      return;
    }
    var zero = p.x.map(function () {
      return 0;
    });
    new uPlot({
      width: WIDTH,
      height: 130,
      legend: { show: false },
      cursor: { show: false },
      scales: { x: { time: false } },
      axes: [{}, { label: "residual (rpm)", size: 70 }],
      series: [
        { label: p.xlabel },
        { label: "measured - model", stroke: MEASURED, fill: MEASURED, width: 0, paths: noPath, points: { show: true, size: 5, fill: MEASURED, stroke: MEASURED } },
        { label: "zero", stroke: CURVE, width: 1, points: { show: false } },
      ],
    }, [p.x, p.residual, zero], strip);
  }

  data.plots.forEach(function (p) {
    drawPlot(p);
    drawResidual(p);
  });
  data.steady.forEach(drawSteady);
  data.steps.forEach(drawSteps);
  data.resp.forEach(drawResp);
  wireZoom();
})();
