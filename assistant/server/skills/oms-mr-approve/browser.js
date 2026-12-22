function runInboxAction(a) {
  "use strict";
  const waiting = {status: "waiting"};
  window[a.slot] = waiting;
  const deadline = Date.now() + 30000;
  const pause = () => new Promise(resolve => setTimeout(resolve, 450));
  // Fixed operation names only. No URLs, selectors, response bodies or errors.
  const trace = [];
  const record = (op, status) => {
    if (a.trace === true && trace.length < 64) trace.push([op, status]);
  };
  const finish = result => { window[a.slot] = a.trace === true ? {...result, trace} : result; };
  async function read(path, op, options = {}) {
    const remaining = deadline - Date.now();
    if (remaining <= 0) throw Error("deadline");
    const signal = AbortSignal.timeout(Math.min(remaining, 5000));
    let response;
    try {
      response = await fetch(path, {
        credentials: "same-origin", redirect: "error", cache: "no-store",
        headers: {"X-Requested-With": "XMLHttpRequest", "Content-Type": "application/json"},
        signal, ...options
      });
    } catch (error) {
      record(op, "no_response");
      throw error;
    }
    const code = response.status;
    record(op, Number.isInteger(code) && code >= 100 && code < 600 ? String(code) : "invalid_response");
    if (!response.ok) throw Error("unavailable");
    return response.json();
  }
  async function chat() {
    if (location.origin !== "https://chatzone.o3t.ru") return {status: "page_changed"};
    const me = await read("/api/v4/users/me", "chat_user");
    if (!a.owner || me.id !== a.owner) return {status: "wrong_account"};
    const path = "/api/v4/posts/" + a.post;
    const post = await read(path, "post");
    const hash = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(post.message));
    const digest = Array.from(new Uint8Array(hash), n => n.toString(16).padStart(2, "0")).join("");
    if (post.id !== a.post || post.channel_id !== a.channel || post.user_id !== a.sender ||
        post.delete_at || post.type || digest !== a.digest) return {status: "message_changed"};
    const reactions = async () => {
      const rows = await read(path + "/reactions", "reactions");
      if (rows !== null && !Array.isArray(rows)) throw Error("invalid reactions");
      return (rows || []).filter(r => r.post_id === a.post && r.user_id === me.id)
        .map(({post_id, user_id, emoji_name}) => ({post_id, user_id, emoji_name}));
    };
    const reacted = async () => (await reactions()).some(r => r.emoji_name === "approved");
    if (a.action === "list_reactions") return {status:"snapshot", snapshot:await reactions()};
    if (await reacted()) {
      if (a.action === "react" || a.action === "submit_reaction") record("skip_reaction", "existing");
      return {status: "reacted"};
    }
    if (a.action === "inspect_post") return {status: "ready"};
    if (!["react", "submit_reaction"].includes(a.action)) return {status: "unavailable"};
    try {
      await read("/api/v4/reactions", "add_reaction", {method: "POST", body: JSON.stringify({
        post_id: a.post, user_id: me.id, emoji_name: "approved"
      })});
    } catch { /* a lost response is not evidence of a failed write */ }
    // A write response is never proof. The standalone formula requests its
    // own independent GET and decides whether archiving is permitted.
    if (a.action === "submit_reaction") return {status:"submitted"};
    return {status: await reacted() ? "reacted" : "reaction_failed"};
  }
  async function git() {
    const exact = () => location.origin === "https://gitlab.ozon.ru" && location.href === a.url &&
      a.url === "https://gitlab.ozon.ru/" + a.project + "/-/merge_requests/" + a.iid;
    if (!exact()) return {status: "page_changed"};
    const me = await read("/api/v4/user", "git_user");
    if (!me.id || !a.owner || me.username !== a.owner || window.gon?.current_username !== a.owner)
      return {status: "wrong_account"};
    const path = "/api/v4/projects/" + encodeURIComponent(a.project) + "/merge_requests/" + a.iid;
    const mr = await read(path, "mr");
    if (mr.web_url !== a.url || String(mr.iid) !== a.iid || !mr.sha || !exact())
      return {status: "page_changed"};
    if (a.action === "read_mr") {
      const entries = (await read(path + "/approvals", "approvals")).approved_by;
      const current = await read(path, "mr");
      if (!exact() || window.gon?.current_username !== a.owner || current.web_url !== a.url ||
          String(current.iid) !== a.iid || current.sha !== mr.sha) return {status: "review_changed"};
      // Only return ids. The formula tests ownership, head and status separately.
      return {status: "snapshot", snapshot: {
        state: current.state, draft: !!(current.draft || current.work_in_progress), sha: current.sha,
        viewer: String(me.id), approvers: entries.filter(e => e.user?.id).map(e => String(e.user.id))
      }};
    }
    if (mr.state !== "opened" || mr.draft || mr.work_in_progress) return {status: "not_open"};
    if ((a.sha || a.action === "verify_approval") && a.sha !== mr.sha)
      return {status: "review_changed"};
    const approved = async () => (await read(path + "/approvals", "approvals")).approved_by
      .some(entry => entry.user?.id === me.id);
    if (await approved()) {
      const current = await read(path, "mr");
      if (!exact() || current.sha !== mr.sha || current.state !== "opened" || current.draft || current.work_in_progress)
        return {status: "review_changed"};
      if (a.action === "approve") record("skip_click", "existing");
      return {status: "approved", sha: mr.sha, existing: true};
    }
    // A recheck can never click, even if the approval has disappeared.
    if (a.action === "verify_approval") return {status: "unknown_outcome"};
    const buttons = () => Array.from(document.querySelectorAll(a.selector ||
      "button.js-approve-button, button[data-qa-selector='approve_button'], button[data-testid='approve-button'], .mr-widget button, .mr-approvals button"
    )).filter(b => !b.closest(".md, .note, [hidden], [inert]") && b.getClientRects().length &&
      getComputedStyle(b).visibility === "visible" && !b.matches(":disabled,[aria-disabled=true],.disabled") &&
      /^(approve|одобрить)$/i.test(b.textContent.trim()) &&
      (!a.labels || a.labels.some(label => label.toLowerCase() === b.textContent.trim().toLowerCase())));
    const locate = () => {
      let found;
      try { found = buttons(); }
      catch (error) { record("dom", "failed"); throw error; }
      record("dom", found.length === 1 ? "ok" : found.length ? "ambiguous" : "missing");
      return found;
    };
    let found = locate();
    for (let i = 0; !found.length && i < 5; i++) { await pause(); found = locate(); }
    if (found.length !== 1) return {status: "no_button"};
    if (a.action === "inspect_mr") return {status: "ready", sha: mr.sha};
    if (a.action !== "approve" || a.sha !== mr.sha || !exact() || window.gon?.current_username !== a.owner)
      return {status: "page_changed"};
    const latest = await read(path, "mr");
    if (latest.sha !== a.sha || latest.web_url !== a.url || latest.state !== "opened" ||
        latest.draft || latest.work_in_progress || !exact()) return {status: "review_changed"};
    found = locate();
    if (found.length !== 1) return {status: "no_button"};
    if (Date.now() >= deadline || !exact() || window.gon?.current_username !== a.owner)
      return {status: "page_changed"};
    try { found[0].click(); }
    catch (error) { record("click", "failed"); throw error; }
    record("click", "ok");
    for (let i = 0; i < 8; i++) {
      await pause();
      if (await approved()) {
        const current = await read(path, "mr");
        return exact() && current.sha === mr.sha && current.state === "opened" && !current.draft && !current.work_in_progress
          ? {status: "approved", sha: mr.sha, existing: false} : {status: "review_changed"};
      }
    }
    return {status: "unknown_outcome"};
  }
  (["react", "inspect_post", "list_reactions", "submit_reaction"].includes(a.action) ? chat() : git())
    .then(finish)
    .catch(() => finish({status: "unknown_outcome"}));
  return waiting.status;
}
