// Draws the charts of report.html from the JSON block (id report-data). No network API, no HTML strings:
// elements are made with the DOM and text is set with textContent. uPlot comes inlined before this script.
(function () {
  "use strict";

  var data = JSON.parse(document.getElementById("report-data").textContent);
  var MEASURED = "#b3261e";
  var MODEL = "#1a56a0";
  var CURVE = "#5f6368";
  var WIDTH = 720;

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
    new uPlot({
      width: WIDTH,
      height: 280,
      scales: { x: { time: false } },
      axes: [{ label: p.xlabel }, { label: p.ylabel, size: 70 }],
      series: mainSeries(p),
    }, mainData(p), chart);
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
})();
