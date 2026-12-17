import {
  db,
  getStyles,
  renderer
} from "./chunk-XYDMP4MJ.js";
import {
  populateCommonDb
} from "./chunk-LYOQ6TCY.js";
import {
  MermaidParseError
} from "./chunk-TRUGJJTP.js";
import {
  createRailroadServices
} from "./chunk-C75HLLU6.js";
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
import "./chunk-VDOAKPCI.js";
import "./chunk-IMGYHZJG.js";
import {
  log
} from "./chunk-ILBYZX73.js";
import "./chunk-VWFIJHVR.js";
import {
  __name
} from "./chunk-UEB47VSI.js";
import "./chunk-KEXKKQVW.js";

// node_modules/mermaid/dist/chunks/mermaid.core/railroadDiagram-Y72NRBL7.mjs
var langiumParser = createRailroadServices().Railroad.parser.LangiumParser;
var transformExpression = __name((expr) => {
  switch (expr.$type) {
    case "RailroadTerminalExpr":
      return {
        type: "terminal",
        value: expr.value
      };
    case "RailroadNonTerminalExpr":
      return {
        type: "nonterminal",
        name: expr.name
      };
    case "RailroadSpecialExpr":
      return {
        type: "special",
        text: expr.text
      };
    case "RailroadSequenceExpr": {
      const elements = expr.elements.map(transformExpression);
      return elements.length === 1 ? elements[0] : { type: "sequence", elements };
    }
    case "RailroadChoiceExpr": {
      const alternatives = expr.alternatives.map(transformExpression);
      return alternatives.length === 1 ? alternatives[0] : { type: "choice", alternatives };
    }
    case "RailroadOptionalExpr":
      return {
        type: "optional",
        element: transformExpression(expr.element)
      };
    case "RailroadOneOrMoreExpr":
      return {
        type: "repetition",
        element: transformExpression(expr.element),
        min: 1,
        max: Infinity
      };
    case "RailroadZeroOrMoreExpr":
      return {
        type: "repetition",
        element: transformExpression(expr.element),
        min: 0,
        max: Infinity
      };
    default:
      throw new Error(`Unsupported railroad expression: ${expr.$type}`);
  }
}, "transformExpression");
var transformRule = __name((rule) => {
  return {
    name: rule.name,
    definition: transformExpression(rule.definition)
  };
}, "transformRule");
var populateDb = __name((ast) => {
  populateCommonDb(ast, db);
  if (ast.title) {
    db.setTitle(ast.title);
  }
  ast.rules.map((rule) => db.addRule(transformRule(rule)));
}, "populateDb");
var parser = {
  parse: __name((input) => {
    db.clear();
    log.debug("[Railroad Parser] Starting Langium parse");
    const result = langiumParser.parse(input);
    if (result.lexerErrors.length > 0 || result.parserErrors.length > 0) {
      throw new MermaidParseError(result);
    }
    const ast = result.value;
    log.debug("[Railroad Parser] Parsed rules:", ast.rules.length);
    populateDb(ast);
    log.debug("[Railroad Parser] Parse complete");
  }, "parse"),
  parser: {
    yy: db
  }
};
var diagram = {
  parser,
  db,
  renderer,
  styles: getStyles
};
var railroadDiagram_default = diagram;
export {
  railroadDiagram_default as default,
  diagram
};
//# sourceMappingURL=railroadDiagram-Y72NRBL7-W4QXZDRG.js.map
