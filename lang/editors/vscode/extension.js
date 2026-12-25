// The Alloy extension: it starts "alloyc lsp" and passes the editor's requests
// on. It is plain JavaScript with no dependencies, so there is nothing to build
// or install.
'use strict';
const vscode = require('vscode');
const cp = require('child_process');
const fs = require('fs');
const path = require('path');

// The alloyc to run: the setting, else the one that installed the extension.
function server() {
  const set = vscode.workspace.getConfiguration('alloy').get('serverPath');
  if (set) return set;
  try {
    const own = JSON.parse(fs.readFileSync(path.join(__dirname, 'server.json'), 'utf8'));
    if (fs.existsSync(own)) return own;
  } catch { /* installed from a file */ }
  return 'alloyc';
}

class Client {
  constructor(command, log, onNotification) {
    this.next = 0;
    this.pending = new Map();
    this.buffer = Buffer.alloc(0);
    this.onNotification = onNotification;
    this.proc = cp.spawn(command, ['lsp'], { stdio: ['pipe', 'pipe', 'pipe'] });
    this.proc.on('error', (e) => this.fail(`cannot start "${command} lsp": ${e.message}. Set alloy.serverPath.`, log));
    this.proc.on('exit', (code) => this.fail(`the language server stopped (status ${code})`, log));
    this.proc.stdin.on('error', () => {});
    this.proc.stderr.on('data', (d) => log.append(d.toString()));
    this.proc.stdout.on('data', (d) => this.read(d));
  }

  fail(message, log) {
    if (this.stopped) return;
    this.stopped = true;
    log.appendLine(message);
    vscode.window.showErrorMessage(`Alloy: ${message}`);
    for (const p of this.pending.values()) p.reject(new Error(message));
    this.pending.clear();
  }

  read(data) {
    this.buffer = Buffer.concat([this.buffer, data]);
    for (;;) {
      const end = this.buffer.indexOf('\r\n\r\n');
      if (end < 0) return;
      const m = /Content-Length: (\d+)/i.exec(this.buffer.slice(0, end).toString());
      const length = m ? Number(m[1]) : 0;
      if (this.buffer.length < end + 4 + length) return;
      const body = this.buffer.slice(end + 4, end + 4 + length).toString();
      this.buffer = this.buffer.slice(end + 4 + length);
      let msg;
      try { msg = JSON.parse(body); } catch { continue; }
      if (msg.method) {
        this.onNotification(msg.method, msg.params);
        continue;
      }
      const p = this.pending.get(msg.id);
      if (!p) continue;
      this.pending.delete(msg.id);
      if (msg.error) p.reject(new Error(msg.error.message));
      else p.resolve(msg.result);
    }
  }

  send(msg) {
    if (this.stopped) return;
    const body = Buffer.from(JSON.stringify({ jsonrpc: '2.0', ...msg }));
    this.proc.stdin.write(`Content-Length: ${body.length}\r\n\r\n`);
    this.proc.stdin.write(body);
  }

  notify(method, params) { this.send({ method, params }); }

  request(method, params) {
    if (this.stopped) return Promise.resolve(null);
    const id = ++this.next;
    return new Promise((resolve, reject) => {
      this.pending.set(id, { resolve, reject });
      this.send({ id, method, params });
    });
  }

  stop() {
    this.stopped = true;
    this.proc.kill();
  }
}

const range = (r) => new vscode.Range(r.start.line, r.start.character, r.end.line, r.end.character);
const location = (l) => new vscode.Location(vscode.Uri.parse(l.uri), range(l.range));
const doc = (d) => ({ uri: d.uri.toString() });
const at = (d, p) => ({ textDocument: doc(d), position: { line: p.line, character: p.character } });

// The protocol's kinds count from 1, VS Code's from 0.
const symbol = (s) => {
  const out = new vscode.DocumentSymbol(s.name, s.detail || '', s.kind - 1, range(s.range), range(s.selectionRange));
  out.children = (s.children || []).map(symbol);
  return out;
};

function activate(context) {
  const log = vscode.window.createOutputChannel('Alloy');
  const diagnostics = vscode.languages.createDiagnosticCollection('alloy');
  const command = server();
  const client = new Client(command, log, (method, params) => {
    if (method !== 'textDocument/publishDiagnostics') return;
    diagnostics.set(vscode.Uri.parse(params.uri), params.diagnostics.map((d) => {
      const out = new vscode.Diagnostic(range(d.range), d.message, vscode.DiagnosticSeverity.Error);
      out.source = d.source;
      return out;
    }));
  });
  client.request('initialize', { processId: process.pid, capabilities: {} })
    .then(() => client.notify('initialized', {}), () => {});

  const mine = (d) => d.languageId === 'alloy' && d.uri.scheme === 'file';
  const open = (d) => {
    if (mine(d)) client.notify('textDocument/didOpen', { textDocument: { uri: d.uri.toString(), languageId: 'alloy', version: d.version, text: d.getText() } });
  };
  context.subscriptions.push(
    log, diagnostics, { dispose: () => client.stop() },
    vscode.workspace.onDidOpenTextDocument(open),
    vscode.workspace.onDidChangeTextDocument((e) => {
      if (mine(e.document)) client.notify('textDocument/didChange', { textDocument: { uri: e.document.uri.toString(), version: e.document.version }, contentChanges: [{ text: e.document.getText() }] });
    }),
    vscode.workspace.onDidCloseTextDocument((d) => {
      if (mine(d)) client.notify('textDocument/didClose', { textDocument: doc(d) });
    }),
  );
  vscode.workspace.textDocuments.forEach(open);

  const selector = { language: 'alloy', scheme: 'file' };
  const languages = vscode.languages;
  context.subscriptions.push(
    languages.registerHoverProvider(selector, {
      async provideHover(d, p) {
        const r = await client.request('textDocument/hover', at(d, p));
        return r && new vscode.Hover(new vscode.MarkdownString(r.contents.value), range(r.range));
      },
    }),
    languages.registerDefinitionProvider(selector, {
      async provideDefinition(d, p) {
        const r = await client.request('textDocument/definition', at(d, p));
        return r && location(r);
      },
    }),
    languages.registerReferenceProvider(selector, {
      async provideReferences(d, p, ctx) {
        const r = await client.request('textDocument/references', { ...at(d, p), context: { includeDeclaration: ctx.includeDeclaration } });
        return (r || []).map(location);
      },
    }),
    languages.registerDocumentSymbolProvider(selector, {
      async provideDocumentSymbols(d) {
        const r = await client.request('textDocument/documentSymbol', { textDocument: doc(d) });
        return (r || []).map(symbol);
      },
    }),
    languages.registerCompletionItemProvider(selector, {
      async provideCompletionItems(d, p) {
        const r = await client.request('textDocument/completion', at(d, p));
        return (r || []).map((i) => {
          const out = new vscode.CompletionItem(i.label, i.kind - 1);
          out.detail = i.detail;
          out.documentation = i.documentation;
          return out;
        });
      },
    }, '.'),
    languages.registerSignatureHelpProvider(selector, {
      async provideSignatureHelp(d, p) {
        const r = await client.request('textDocument/signatureHelp', at(d, p));
        if (!r) return null;
        const out = new vscode.SignatureHelp();
        out.signatures = r.signatures.map((s) => {
          const info = new vscode.SignatureInformation(s.label, s.documentation);
          info.parameters = s.parameters.map((q) => new vscode.ParameterInformation(q.label));
          return info;
        });
        out.activeSignature = r.activeSignature;
        out.activeParameter = r.activeParameter;
        return out;
      },
    }, '(', ','),
    languages.registerRenameProvider(selector, {
      async prepareRename(d, p) {
        const r = await client.request('textDocument/prepareRename', at(d, p));
        return r && { range: range(r.range), placeholder: r.placeholder };
      },
      async provideRenameEdits(d, p, newName) {
        const r = await client.request('textDocument/rename', { ...at(d, p), newName });
        const edit = new vscode.WorkspaceEdit();
        for (const [uri, edits] of Object.entries(r.changes)) {
          for (const e of edits) edit.replace(vscode.Uri.parse(uri), range(e.range), e.newText);
        }
        return edit;
      },
    }),
    languages.registerDocumentFormattingEditProvider(selector, {
      async provideDocumentFormattingEdits(d) {
        const r = await client.request('textDocument/formatting', { textDocument: doc(d), options: {} });
        return (r || []).map((e) => vscode.TextEdit.replace(range(e.range), e.newText));
      },
    }),
  );
}

module.exports = { activate, deactivate() {}, Client };
