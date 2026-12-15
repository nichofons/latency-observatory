"""Generate one architecture flow diagram per milestone (M0-M5).

Each image shows the whole system as it stands after that milestone:
components added in the milestone are highlighted, earlier ones are grey.
Run: python docs/diagrams/gen.py
"""

from pathlib import Path
from xml.sax.saxutils import escape

OUT = Path(__file__).parent
W, H = 1120, 780

PHASES = [
    ("M0", "Make reqtrace's timing code importable",
     ["Move internal/trace to a public trace/ package (git mv, no API change)",
      "reqtrace CLI keeps working; tag v0.2.0 once the PR is merged",
      "Other modules, like the observatory, can now import it"]),
    ("M1", "Probe and collector running locally",
     ["Probe loop times every allow-listed target with reqtrace/trace",
      "Collector verifies HMAC-signed results and writes them to SQLite",
      "Tests (unit + httptest integration) and CI with lint from the first commit"]),
    ("M2", "Dashboard",
     ["p50/p95 per phase, region and target over 24 h and 7 d",
      "Visitors pick from fixed lists only: no URL input, so no SSRF",
      "README with a real dashboard screenshot"]),
    ("M3", "Deployed to 3 regions with Terraform",
     ["Lambda probes in Oregon, Frankfurt and Singapore, run each minute by EventBridge",
      "Collector on a Lightsail Nano behind Caddy (HTTPS); Litestream backs SQLite up to S3",
      "Terraform for all of it; GitHub Actions deploys through OIDC, no stored keys"]),
    ("M4", "SLO, alerting and incidents",
     ["SLO on your site: ~99% good probes over 28 days, multi-window burn-rate alerts",
      "Alerts go to an ntfy push and an auto-opened GitHub issue labelled incident",
      "Public status page; postmortems in docs/incidents/; cost and wind-down doc"]),
    ("M5", "X1: anomaly model (after 3+ weeks of data)",
     ["Nightly retrain: quantile XGBoost predicts each phase's p10-p90 band",
      "Collector scores probes against the band (ONNX) and explains alerts with SHAP",
      "Honest baselines: seasonal-naive and rolling median; coverage + pinball loss"]),
]

# id: (x, y, w, h, title, subtitle, first_phase, last_phase, {phase: (title, sub)})
NODES = {
    "terraform": (290, 590, 180, 58, "Terraform", "provisions all cloud parts", 3, 9, {}),
    "gha": (20, 590, 180, 58, "GitHub Actions", "tests, race detector, lint", 1, 9,
            {3: ("GitHub Actions", "CI + deploy via OIDC")}),
    "targets": (20, 300, 180, 70, "Target allow-list", "~10 endpoints + your site", 1, 9, {}),
    "cli": (20, 470, 180, 58, "reqtrace CLI", "main.go, unchanged behaviour", 0, 0, {}),
    "internal": (20, 330, 180, 58, "internal/trace", "not importable by others", 0, 0, {}),
    "scheduler": (290, 110, 180, 58, "EventBridge Scheduler", "every minute, per region", 3, 9, {}),
    "probe": (290, 255, 180, 160, "Probe", "local loop, cold connections", 1, 2, {}),
    "p_or": (290, 215, 180, 58, "Lambda probe", "us-west-2 · Oregon", 3, 9, {}),
    "p_fra": (290, 306, 180, 58, "Lambda probe", "eu-central-1 · Frankfurt", 3, 9, {}),
    "p_sin": (290, 397, 180, 58, "Lambda probe", "ap-southeast-1 · Singapore", 3, 9, {}),
    "trace": (290, 490, 180, 58, "reqtrace/trace", "public package · v0.2.0", 0, 9,
              {0: ("trace/", "public package · v0.2.0")}),
    "caddy": (575, 200, 280, 44, "Caddy · HTTPS", "", 3, 9, {}),
    "collector": (575, 270, 280, 62, "Collector (Go)", "verifies HMAC, stores, serves pages", 1, 9, {}),
    "slo": (730, 352, 125, 62, "SLO engine", "burn rate 1 h / 6 h", 4, 9, {}),
    "infer": (575, 352, 125, 62, "Anomaly band", "ONNX + SHAP", 5, 9, {}),
    "sqlite": (655, 436, 200, 58, "SQLite (WAL)", "raw 90 d + hourly rollups", 1, 9, {}),
    "s3": (575, 590, 200, 58, "S3 bucket", "Litestream backups", 3, 9,
           {5: ("S3 bucket", "backups + versioned models")}),
    "retrain": (870, 590, 200, 58, "Nightly retrain", "Python · quantile XGBoost", 5, 9, {}),
    "visitors": (910, 110, 190, 58, "Visitors", "fixed selectors, no URL input", 2, 9, {}),
    "dash": (910, 270, 190, 62, "Dashboard", "HTMX + uPlot · p50/p95", 2, 9,
             {5: ("Dashboard", "+ predicted band, SHAP")}),
    "status": (910, 352, 190, 50, "Status page", "", 4, 9, {}),
    "ntfy": (910, 418, 190, 44, "ntfy push", "", 4, 9, {}),
    "issue": (910, 478, 190, 58, "GitHub issue: incident", "→ docs/incidents postmortem", 4, 9, {}),
}

# (from, from_side, to, to_side, label, first_phase, last_phase, dashed)
EDGES = [
    ("internal", "r", "trace", "l", "git mv", 0, 0, False),
    ("cli", "r", "trace", "l", "imports", 0, 0, False),
    ("trace", "t", "probe", "b", "imported by", 1, 2, True),
    ("trace", "t", "p_sin", "b", "imported by", 3, 9, True),
    ("probe", "l", "targets", "r", "HTTP probe", 1, 2, False),
    ("probe", "r", "collector", "l", "results", 1, 2, False),
    ("scheduler", "b", "p_or", "t", "invoke", 3, 9, False),
    ("p_or", "l", "targets", "r", "", 3, 9, False),
    ("p_fra", "l", "targets", "r", "HTTP probe", 3, 9, False),
    ("p_sin", "l", "targets", "r", "", 3, 9, False),
    ("p_or", "r", "caddy", "l", "results", 3, 9, False),
    ("p_fra", "r", "caddy", "l", "", 3, 9, False),
    ("p_sin", "r", "caddy", "l", "", 3, 9, False),
    ("caddy", "b", "collector", "t", "", 3, 9, False),
    ("collector", "b", "sqlite", "t-40", "write", 1, 4, False),
    ("collector", "b", "sqlite", "t-40", "", 5, 9, False),  # label would hit infer->slo
    ("collector", "r", "dash", "l", "", 2, 9, False),
    ("visitors", "b", "dash", "t", "view", 2, 9, False),
    ("sqlite", "b", "s3", "t+80", "Litestream", 3, 9, False),
    ("sqlite", "t+37", "slo", "b", "read", 4, 9, False),
    ("slo", "r", "status", "l", "", 4, 9, False),
    ("slo", "r", "ntfy", "l", "", 4, 9, False),
    ("slo", "r", "issue", "l", "alert", 4, 9, False),
    ("s3", "r", "retrain", "l", "nightly", 5, 9, False),
    ("s3", "t-38", "infer", "b", "load model", 5, 9, True),
    ("infer", "r", "slo", "l", "", 5, 9, False),
    ("gha", "r", "terraform", "l", "apply", 3, 9, True),
]

NEW_FILL, NEW_STROKE, NEW_TEXT = "#dbeafe", "#2563eb", "#1e3a8a"
OLD_FILL, OLD_STROKE, OLD_TEXT = "#f4f4f5", "#a1a1aa", "#3f3f46"
FONT = "font-family=\"system-ui, -apple-system, 'Segoe UI', sans-serif\""


def anchor(n, side):
    """side is l/r/t/b, optionally followed by a signed offset along the edge, e.g. "t-75"."""
    x, y, w, h = n[:4]
    off = float(side[1:]) if len(side) > 1 else 0.0
    return {"l": (x, y + h / 2 + off), "r": (x + w, y + h / 2 + off),
            "t": (x + w / 2 + off, y), "b": (x + w / 2 + off, y + h)}[side[0]]


def route(a, sa, b, sb):
    (x1, y1), (x2, y2) = a, b
    if sa in "lr" and sb in "lr":
        mx = (x1 + x2) / 2
        return [(x1, y1), (mx, y1), (mx, y2), (x2, y2)]
    if sa in "tb" and sb in "tb":
        my = (y1 + y2) / 2
        return [(x1, y1), (x1, my), (x2, my), (x2, y2)]
    if sa in "lr":
        return [(x1, y1), (x2, y1), (x2, y2)]
    return [(x1, y1), (x1, y2), (x2, y2)]


def svg(phase):
    code, title, bullets = PHASES[phase]
    out = [f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {W} {H}" width="{W}" height="{H}" {FONT}>',
           '<defs>'
           '<marker id="a" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse">'
           '<path d="M0,0 L10,5 L0,10 z" fill="#52525b"/></marker>'
           '<marker id="an" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse">'
           f'<path d="M0,0 L10,5 L0,10 z" fill="{NEW_STROKE}"/></marker></defs>',
           f'<rect width="{W}" height="{H}" fill="#ffffff"/>',
           f'<text x="30" y="46" font-size="24" font-weight="700" fill="#18181b">{code} · {escape(title)}</text>',
           '<text x="30" y="74" font-size="14" fill="#71717a">Latency observatory · architecture after this milestone</text>']
    # legend
    out.append(f'<rect x="760" y="34" width="16" height="16" rx="3" fill="{NEW_FILL}" stroke="{NEW_STROKE}" stroke-width="1.5"/>'
               f'<text x="782" y="47" font-size="13" fill="#3f3f46">added in {code}</text>'
               f'<rect x="900" y="34" width="16" height="16" rx="3" fill="{OLD_FILL}" stroke="{OLD_STROKE}" stroke-width="1.5"/>'
               '<text x="922" y="47" font-size="13" fill="#3f3f46">built earlier</text>')

    def visible(first, last):
        return first <= phase <= last

    # Lightsail frame
    if phase >= 3:
        new = phase == 3
        out.append(f'<rect x="562" y="160" width="306" height="350" rx="12" fill="none" '
                   f'stroke="{NEW_STROKE if new else OLD_STROKE}" stroke-dasharray="6 5" stroke-width="1.5"/>'
                   f'<text x="577" y="182" font-size="13" font-weight="600" fill="{NEW_TEXT if new else OLD_TEXT}">'
                   'Lightsail Nano · $5/mo</text>')
    if phase == 0:
        out.append('<rect x="10" y="290" width="475" height="290" rx="12" fill="none" stroke="#a1a1aa" '
                   'stroke-dasharray="6 5" stroke-width="1.5"/>'
                   '<text x="30" y="312" font-size="13" font-weight="600" fill="#3f3f46">'
                   'github.com/nichofons/reqtrace · branch + PR</text>'
                   '<text x="575" y="420" font-size="15" fill="#71717a">The observatory repo starts in M1,</text>'
                   '<text x="575" y="442" font-size="15" fill="#71717a">importing github.com/nichofons/reqtrace/trace.</text>')

    for e in EDGES:
        fa, sa, tb, sb, label, first, last, dashed = e
        if not visible(first, last):
            continue
        new = first == phase
        pts = route(anchor(NODES[fa], sa), sa[0], anchor(NODES[tb], sb), sb[0])
        d = " ".join(f"{'M' if i == 0 else 'L'}{x:.0f},{y:.0f}" for i, (x, y) in enumerate(pts))
        color = NEW_STROKE if new else "#71717a"
        dash = ' stroke-dasharray="5 4"' if dashed else ""
        out.append(f'<path d="{d}" fill="none" stroke="{color}" stroke-width="1.6"{dash} '
                   f'marker-end="url(#{"an" if new else "a"})"/>')
        if label:
            (x1, y1), (x2, y2) = pts[len(pts) // 2 - 1], pts[len(pts) // 2]
            lx, ly = (x1 + x2) / 2, (y1 + y2) / 2
            tw = len(label) * 6.4 + 10
            out.append(f'<rect x="{lx - tw / 2:.0f}" y="{ly - 10:.0f}" width="{tw:.0f}" height="18" rx="4" fill="#ffffff"/>'
                       f'<text x="{lx:.0f}" y="{ly + 4:.0f}" font-size="11.5" text-anchor="middle" '
                       f'fill="{NEW_TEXT if new else "#52525b"}">{escape(label)}</text>')

    for nid, n in NODES.items():
        x, y, w, h, t, sub, first, last, over = n
        if not visible(first, last):
            continue
        if phase in over:
            t, sub = over[phase]
        changed = phase in over and first != phase
        new = first == phase or changed
        fill, stroke, tc = (NEW_FILL, NEW_STROKE, NEW_TEXT) if new else (OLD_FILL, OLD_STROKE, OLD_TEXT)
        out.append(f'<rect x="{x}" y="{y}" width="{w}" height="{h}" rx="8" fill="{fill}" stroke="{stroke}" stroke-width="1.6"/>')
        cy = y + h / 2 + (0 if not sub else -4)
        out.append(f'<text x="{x + w / 2}" y="{cy + 5:.0f}" font-size="14.5" font-weight="600" text-anchor="middle" fill="{tc}">{escape(t)}</text>')
        if sub:
            out.append(f'<text x="{x + w / 2}" y="{cy + 23:.0f}" font-size="12" text-anchor="middle" fill="{tc}" opacity="0.85">{escape(sub)}</text>')
        if changed and first != phase:
            out.append(f'<text x="{x + w - 6}" y="{y + 13}" font-size="10" font-weight="700" text-anchor="end" fill="{NEW_STROKE}">UPDATED</text>')

    # deliverables
    out.append(f'<rect x="15" y="668" width="{W - 30}" height="100" rx="10" fill="#fafafa" stroke="#e4e4e7"/>'
               f'<text x="32" y="692" font-size="13" font-weight="700" fill="#18181b">What {code} delivers</text>')
    for i, b in enumerate(bullets):
        out.append(f'<text x="32" y="{714 + i * 20}" font-size="13" fill="#3f3f46">• {escape(b)}</text>')
    out.append("</svg>")
    return "\n".join(out)


if __name__ == "__main__":
    names = ["reqtrace", "local", "dashboard", "deploy", "slo", "x1"]
    for p, name in enumerate(names):
        (OUT / f"m{p}-{name}.svg").write_text(svg(p), encoding="utf-8")
        print("wrote", f"m{p}-{name}.svg")
