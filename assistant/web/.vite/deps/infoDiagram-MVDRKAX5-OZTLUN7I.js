import {
  parse
} from "./chunk-TRUGJJTP.js";
import "./chunk-C75HLLU6.js";
import "./chunk-ECUBHE43.js";
import "./chunk-D3WG7OVW.js";
import "./chunk-XJWNVC6B.js";
import "./chunk-ZYXAYWYU.js";
import "./chunk-EC5NYGOU.js";
import "./chunk-EWYNTGRT.js";
import "./chunk-2HS2EXZM.js";
import "./chunk-AFLCT7XN.js";
import "./chunk-U3XZWRGB.js";
import "./chunk-VBTC6XOX.js";
import "./chunk-OYNWJQTN.js";
import "./chunk-STGGRBUW.js";
import "./chunk-SMICDBUP.js";
import "./chunk-SIPISAWU.js";
import "./chunk-76YV5FSB.js";
import {
  selectSvgElement
} from "./chunk-VDOAKPCI.js";
import {
  configureSvgSize
} from "./chunk-IMGYHZJG.js";
import {
  log
} from "./chunk-ILBYZX73.js";
import "./chunk-VWFIJHVR.js";
import {
  __name
} from "./chunk-UEB47VSI.js";
import "./chunk-KEXKKQVW.js";

// node_modules/mermaid/dist/chunks/mermaid.core/infoDiagram-MVDRKAX5.mjs
var parser = {
  parse: __name(async (input) => {
    const ast = await parse("info", input);
    log.debug(ast);
  }, "parse")
};
var DEFAULT_INFO_DB = {
  version: "12.2.0" + (true ? "" : "-tiny")
};
var getVersion = __name(() => DEFAULT_INFO_DB.version, "getVersion");
var db = {
  getVersion
};
var draw = __name((text, id, version) => {
  log.debug("rendering info diagram\n" + text);
  const svg = selectSvgElement(id);
  configureSvgSize(svg, 100, 400, true);
  const group = svg.append("g");
  group.append("text").attr("x", 100).attr("y", 40).attr("class", "version").attr("font-size", 32).style("text-anchor", "middle").text(`v${version}`);
}, "draw");
var renderer = { draw };
var diagram = {
  parser,
  db,
  renderer
};
export {
  diagram
};
//# sourceMappingURL=infoDiagram-MVDRKAX5-OZTLUN7I.js.map
