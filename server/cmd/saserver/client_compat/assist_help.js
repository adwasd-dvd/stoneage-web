export class ScriptHelp {
  constructor(parent, send) {
    this.send = send;
    this.group = parent.appendChild(document.createElement("div"));
    this.ask = this.group.appendChild(document.createElement("button"));
    this.ask.type = "button";
    this.ask.textContent = "脚本求助";
    this.ask.onclick = () => {
      this.ask.disabled = true;
      this.output.textContent = "正在请求诊断…";
      this.send({ pauseId: this.pauseId });
    };
    this.output = this.group.appendChild(document.createElement("output"));
    this.output.setAttribute("role", "status");
    this.apply = this.group.appendChild(document.createElement("button"));
    this.apply.type = "button";
    this.apply.textContent = "确认并继续原步骤";
    this.apply.onclick = () => {
      this.apply.disabled = true;
      this.send({ pauseId: this.pauseId, previewId: this.previewId });
    };
    this.show("");
  }

  show(pauseId = "") {
    if (this.pauseId === pauseId) return;
    this.pauseId = pauseId;
    this.previewId = "";
    this.group.hidden = !pauseId;
    this.ask.disabled = this.apply.disabled = false;
    this.apply.hidden = true;
    this.output.textContent = "";
  }

  report({ pauseId, state, detail, previewId }) {
    if (!this.pauseId || this.pauseId !== pauseId) return;
    this.previewId = previewId;
    this.ask.disabled = state === "pending" || !!previewId || state === "kept";
    this.output.textContent = detail;
    this.apply.hidden = !previewId;
    this.apply.disabled = !previewId;
  }
}
