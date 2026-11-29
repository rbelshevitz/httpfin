package report

import (
	"bytes"
	"html/template"
	"httpfin/internal/model"
	"net/http"
	"strconv"
	"strings"
	"time"
)

var statusPageTemplate = template.Must(template.New("status-page").Funcs(template.FuncMap{
	"shortURL": shortURL, "shortUA": shortUA, "shortPoint": shortPoint,
	"transportLabel": transportLabel, "httpStatusClass": httpStatusClass,
	"riskClass": riskClass, "baselineClass": baselineClass,
	"profileClass":        profileClass,
	"deviceClass":         deviceClass,
	"fingerprintCoverage": fingerprintCoverage,
	"diffCount":           func(c model.Connection) int { return len(c.Diff) },
}).Parse(`<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>httpfin — observations</title><style>*{box-sizing:border-box}body{margin:0;padding:12px 16px;font:12px Arial,Helvetica,sans-serif;color:#20252b;background:#fff}.top{display:flex;justify-content:space-between;border-bottom:1px solid #cfd4d9;padding-bottom:8px;margin-bottom:10px}.brand{font-weight:bold;font-size:14px}.brand span{font-weight:normal;color:#69737d}.live{border:1px solid #aeb6be;padding:2px 6px}.summary{color:#5f6973;margin:0 0 10px}.wrap{overflow:auto;border:1px solid #bfc6cc}table{border-collapse:collapse;width:100%;min-width:1240px}th{background:#fff;color:#4d5862;font-size:10px;text-align:left;text-transform:uppercase}th,td{border-bottom:1px solid #dfe3e6;padding:5px 6px;white-space:nowrap;vertical-align:top}.mono,code{font-family:ui-monospace,SFMono-Regular,Consolas,monospace}.path,.ua{max-width:240px;overflow:hidden;text-overflow:ellipsis}.status.s2{color:#18733d}.status.s3{color:#245da8}.status.s4{color:#9b6800}.status.s5{color:#a42f2f}.profile,.badge{display:inline-block;border:1px solid #c8ced4;border-radius:0;padding:1px 4px;font-size:11px}.badge.high,.badge.mismatch{border-color:#a84a4a;color:#852b2b}.badge.review{border-color:#a87920;color:#745000}.badge.low,.badge.matched{border-color:#518568;color:#2b6543}small{display:block;color:#69737d;font-size:10px;max-width:220px;overflow:hidden;text-overflow:ellipsis}details{white-space:normal}summary{cursor:pointer;color:#59646e}.detail{margin-top:5px;padding:7px;border:1px solid #cfd4d9;min-width:560px;display:grid;grid-template-columns:repeat(4,1fr);gap:5px 12px}.detail h4{grid-column:1/-1;margin:0;font-size:10px;text-transform:uppercase;color:#59646e}.detail b{display:block;font-size:10px;color:#69737d;font-weight:normal}.detail code{font-size:11px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}.empty{text-align:center;color:#69737d;padding:16px}</style></head><body><header class="top"><div class="brand">httpfin <span>/ observations</span></div><div class="live" id="mode">{{if .Live}}live{{else}}snapshot{{end}}</div></header><p class="summary" id="summary">{{.Snapshot.Total}} observations · FP coverage {{fingerprintCoverage .Snapshot}} · inspect a row for full evidence</p><div class="wrap"><table><thead><tr><th>Time</th><th>IP</th><th>Method</th><th>Path</th><th>HTTP</th><th>ms</th><th>Profile</th><th>Risk</th><th>Baseline</th><th>TLS / ALPN</th><th>SNI</th><th>UA</th><th>Point</th><th></th></tr></thead><tbody id="rows">{{range .Snapshot.Recent}}<tr><td class="mono" title="{{.Timestamp}}">{{.Timestamp.Format "15:04:05"}}</td><td class="mono">{{.ClientIP}}</td><td class="mono">{{.Method}}</td><td class="path" title="{{.URL}}">{{shortURL .URL}}</td><td class="status {{httpStatusClass .Status}}">{{.Status}}</td><td>{{if .ElapsedMS}}{{.ElapsedMS}}{{else}}—{{end}}</td><td><span class="profile">{{or .DetectedProfile "unknown"}}</span></td><td><span class="badge {{riskClass .Risk}}">{{or .Risk "—"}}</span></td><td><span class="badge {{baselineClass .BaselineStatus}}">{{or .BaselineStatus "—"}}</span></td><td>{{transportLabel .TLSVersion .ALPN}}</td><td>{{or .SNI "—"}}</td><td class="ua" title="{{.UserAgent}}">{{shortUA .UserAgent}}</td><td>{{shortPoint .ObservationPoint}}</td><td><details><summary>inspect</summary><div class="detail"><h4>Access</h4><div><b>id</b><code>{{.ID}}</code></div><div><b>bytes</b><code>{{.Bytes}}</code></div><div><b>protocol</b><code>{{or .Protocol "—"}}</code></div><div><b>time</b><code>{{.Timestamp}}</code></div><h4>Client</h4><div><b>user_agent</b><code>{{or .UserAgent "—"}}</code></div><div><b>profile</b><code>{{or .DetectedProfile "—"}}</code></div><div><b>ua_consistency</b><code>{{or .UAConsistency "—"}}</code></div><h4>TLS</h4><div><b>tls_version</b><code>{{or .TLSVersion "—"}}</code></div><div><b>sni</b><code>{{or .SNI "—"}}</code></div><div><b>alpn</b><code>{{or .ALPN "—"}}</code></div><div><b>offered_alpn</b><code>{{or .ALPNOffered "—"}}</code></div><h4>Fingerprints</h4><div><b>ja3</b><code>{{or .JA3 "not collected"}}</code></div><div><b>ja4</b><code>{{or .JA4 "not collected"}}</code></div><div><b>client_hello</b><code>{{or .ClientHelloSig "not collected"}}</code></div><div><b>http2</b><code>{{or .HTTP2Fingerprint "not collected"}}</code></div><h4>Classification</h4><div><b>risk</b><code>{{or .Risk "—"}}</code></div><div><b>baseline</b><code>{{or .BaselineStatus "—"}}</code></div><div><b>observation_point</b><code>{{or .ObservationPoint "—"}}</code></div></div></details></td></tr>{{else}}<tr><td colspan="14" class="empty">No observations yet.</td></tr>{{end}}</tbody></table></div></body></html>`))

func WriteStatusHTML(w http.ResponseWriter, snapshot Snapshot, live bool) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if !live {
		w.Header().Set("Content-Disposition", `attachment; filename="httpfin-report.html"`)
	}
	var body bytes.Buffer
	data := struct {
		Snapshot
		Live bool
	}{snapshot, live}
	if err := statusPageTemplate.Execute(&body, data); err != nil {
		return
	}
	html := body.String()
	for _, row := range snapshot.Recent {
		profile := row.DetectedProfile
		if profile == "" {
			profile = "unknown"
		}
		old := `<span class="profile">` + template.HTMLEscapeString(profile) + `</span>`
		updated := `<span class="profile ` + profileClass(row.DetectedProfile) + `">` + template.HTMLEscapeString(profile) + `</span>`
		html = strings.Replace(html, old, updated, 1)
	}
	html = strings.Replace(html, "<th>Profile</th>", "<th>Profile</th><th>Device</th>", 1)
	for index, row := range snapshot.Recent {
		profile := row.DetectedProfile
		if profile == "" {
			profile = "unknown"
		}
		profileHTML := `<span class="profile ` + profileClass(row.DetectedProfile) + `">` + template.HTMLEscapeString(profile) + `</span></td>`
		deviceHTML := `<td><span class="badge device-badge" title="` + template.HTMLEscapeString(row.DeviceSignal+" / "+row.DeviceConfidence) + `">` + template.HTMLEscapeString(deviceClass(row.DeviceClass, row.Platform)) + `</span></td>`
		html = replaceNth(html, profileHTML+`<td><span class="badge`, profileHTML+deviceHTML+`<td><span class="badge`, index)
		html = replaceNth(html, `<div><b>profile</b><code>`+template.HTMLEscapeString(profile)+`</code></div>`, `<div><b>profile</b><code>`+template.HTMLEscapeString(profile)+`</code></div><div><b>device</b><code>`+template.HTMLEscapeString(deviceClass(row.DeviceClass, row.Platform))+`</code></div><div><b>device_signal</b><code>`+template.HTMLEscapeString(row.DeviceSignal+" / "+row.DeviceConfidence)+`</code></div>`, index)
	}
	// This is an internal client-traffic view, not a public uptime status page.
	html = strings.Replace(html, "Client behavior investigation", "Client traffic overview", 1)
	html = strings.Replace(html, "client traffic map", "who is calling the API", 1)
	html = strings.Replace(html, "Select a connection to inspect its transport and fingerprint signals.", "Filter by source, User-Agent or route to see who is calling the API.", 1)
	html = strings.Replace(html, "<label>Sources</label>", "<label>Client sources</label>", 1)
	// The compact legacy refresh script is kept for compatibility, but these
	// fields are not part of the current compact layout.
	html = strings.Replace(html, "document.querySelector('#errors').textContent=s.errors;", "", 1)
	html = strings.Replace(html, "document.querySelector('#evidence').textContent=Math.round(100*(s.evidence.tls+s.evidence.alpn+s.evidence.client_hello+s.evidence.ja3+s.evidence.ja4+s.evidence.http2)/(Math.max(1,s.total)*6))+'%';", "", 1)
	filters := `<div class="filters" role="search"><label>Find <input id="row-filter" type="search" placeholder="IP, path, UA, session…" autocomplete="off"></label><label>HTTP <select id="status-filter"><option value="all">all</option><option value="2">2xx</option><option value="3">3xx</option><option value="4">4xx</option><option value="5">5xx</option></select></label><label>Profile <select id="profile-filter"><option value="all">all</option></select></label><label class="check"><input id="changes-filter" type="checkbox"> changes only</label><span id="filter-count"></span></div>`
	html = strings.Replace(html, `</p><div class="wrap">`, `</p>`+filters+renderClientSources(snapshot.Sources)+`<div class="wrap">`, 1)
	html = strings.Replace(html, "<th>Point</th><th></th>", "<th>Point</th><th>Backend</th><th>Changes</th><th>Session</th><th></th>", 1)
	for _, row := range snapshot.Recent {
		changeCount := "—"
		if len(row.Diff) > 0 {
			changeCount = strconv.Itoa(len(row.Diff))
		}
		session := row.SessionID
		if session == "" {
			session = "—"
		}
		backend := backendLabel(row)
		cells := `<td class="backend" title="` + template.HTMLEscapeString(backend) + `">` + template.HTMLEscapeString(backend) + `</td><td><span class="change-count">` + changeCount + `</span></td><td class="session" title="` + template.HTMLEscapeString(row.SessionID) + `">` + template.HTMLEscapeString(session) + `</td>`
		html = strings.Replace(html, "<td><details><summary>inspect</summary>", cells+"<td><details><summary>inspect</summary>", 1)
		html = strings.Replace(html, `<td><details><summary>inspect</summary>`, `<td><details data-observation-id="`+template.HTMLEscapeString(row.ID)+`"><summary>inspect</summary>`, 1)
		if len(row.Diff) == 0 {
			continue
		}
		html = strings.Replace(html, "<h4>Classification</h4>", "<h4>Changes</h4>"+renderDiff(row.Diff)+"<h4>Classification</h4>", 1)
	}
	html = strings.Replace(html, "<th>Point</th>", "<th>Detect</th>", 1)
	html = strings.Replace(html, " observations · FP coverage "+fingerprintCoverage(snapshot)+" · inspect a row for full evidence", " observations · inspect a row for full evidence", 1)
	html = strings.Replace(html, ">unknown</span>", ">—</span>", -1)
	html = strings.Replace(html, "<th>Risk</th>", "", 1)
	for _, row := range snapshot.Recent {
		risk := row.Risk
		if risk == "" {
			risk = "—"
		}
		riskCell := `<td><span class="badge ` + riskClass(row.Risk) + `">` + risk + `</span></td>`
		html = strings.Replace(html, riskCell, "", 1)
		riskDetail := `<div><b>risk</b><code>` + template.HTMLEscapeString(risk) + `</code></div>`
		html = strings.Replace(html, riskDetail, "", 1)
	}
	html = strings.Replace(html, "<th>Baseline</th>", "", 1)
	for _, row := range snapshot.Recent {
		baseline := row.BaselineStatus
		if baseline == "" {
			baseline = "—"
		}
		cell := `<td><span class="badge ` + baselineClass(row.BaselineStatus) + `">` + baseline + `</span></td>`
		html = strings.Replace(html, cell, "", 1)
		baselineDetail := `<div><b>baseline</b><code>` + template.HTMLEscapeString(baseline) + `</code></div>`
		html = strings.Replace(html, baselineDetail, "", 1)
	}
	html = strings.Replace(html, `colspan="17"`, `colspan="16"`, 1)
	if !snapshot.GeneratedAt.IsZero() {
		html = strings.Replace(html, `httpfin <span>/ observations</span>`, `httpfin <span>/ observations</span> <span class="timezone">time: `+timezoneLabel(snapshot)+`</span>`, 1)
	}
	for _, row := range snapshot.Recent {
		visible := row.Timestamp.Format("15:04:05")
		withDate := row.Timestamp.In(reportLocation()).Format("02 Jan 15:04:05")
		html = strings.Replace(html, ">"+visible+"</td>", ">"+withDate+"</td>", 1)
		rawTime := template.HTMLEscapeString(row.Timestamp.String())
		rawTime = strings.ReplaceAll(rawTime, "+", "&#43;")
		localTime := template.HTMLEscapeString(row.Timestamp.In(reportLocation()).Format("2006-01-02 15:04:05 MST (UTC-07:00)"))
		html = strings.Replace(html, ">"+rawTime+"</code>", ">"+localTime+"</code>", 1)
		transport := transportLabel(row.TLSVersion, row.ALPN)
		if transport != "—" {
			transportHTML := template.HTMLEscapeString(transport)
			html = strings.Replace(html, ">"+transportHTML+"</td>", `><span class="indicator evidence-indicator">`+transportHTML+`</span></td>`, 1)
		}
	}
	for _, method := range []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"} {
		html = strings.Replace(html, ` class="mono">`+method+`</td>`, `><span class="indicator method-indicator">`+method+`</span></td>`, -1)
	}
	for _, row := range snapshot.Recent {
		status := strconv.Itoa(row.Status)
		class := httpStatusClass(row.Status)
		html = strings.Replace(html, `class="status `+class+`">`+status+`</td>`, `class="status `+class+`"><span class="indicator status-indicator">`+status+`</span></td>`, 1)
	}
	html = strings.Replace(html, "</head>", "<style>"+statusPolishCSS+`.change-count{display:inline-block;min-width:1.4em;padding:1px 4px;border:1px solid #a87920;color:#745000;text-align:center}.session{max-width:150px;overflow:hidden;text-overflow:ellipsis}.session:not([title=""]){font-family:ui-monospace,SFMono-Regular,Consolas,monospace}.filters{display:flex;flex-wrap:wrap;align-items:center;gap:7px 12px;margin:0 0 10px;padding:7px 8px;border:1px solid #cfd4d9;background:#fafbfc;color:#59646e}.filters label{display:flex;align-items:center;gap:5px;font-size:11px}.filters input[type=search],.filters select{height:25px;border:1px solid #aeb6be;background:#fff;color:#20252b;padding:2px 6px;font:12px Arial,Helvetica,sans-serif}.filters input[type=search]{width:260px;max-width:55vw}.filters .check{margin-left:auto}.filters #filter-count{font-size:11px;color:#69737d}</style></head>`, 1)
	html = strings.Replace(html, "</head>", "<style>"+statusSourceCSS+"</style></head>", 1)
	html = strings.Replace(html, "</head>", "<style>"+profileBadgeCSS+"</style></head>", 1)
	if live {
		html = strings.Replace(html, `<summary>inspect</summary><div class="detail">`, `<summary>inspect</summary><div class="detail"><div class="ajax-detail" style="grid-column:1/-1"><b>api detail</b><code>selecting…</code></div><button class="detail-close" type="button" aria-label="Close details" onclick="this.closest('details').removeAttribute('open')">close</button>`, -1)
	} else {
		html = strings.Replace(html, `<summary>inspect</summary><div class="detail">`, `<summary>inspect</summary><div class="detail"><button class="detail-close" type="button" aria-label="Close details" onclick="this.closest('details').removeAttribute('open')">close</button>`, -1)
	}
	html = strings.Replace(html, "</body>", statusLegendHTMLNoClassification+`<script>`+statusFilterScript+`</script><script>`+profileFilterScript+`</script></body>`, 1)
	html = strings.Replace(html, `</div><script>`+statusFilterScript, `<div class="legend-item"><code class="legend-term">Device</code> mobile/tablet/desktop and platform are passive UA/Client-Hints classification; the badge also carries signal source and confidence.</div></div><script>`+statusFilterScript, 1)
	if live {
		html = strings.Replace(html, `</body>`, `<script>`+string(jqueryJS)+`</script><script>`+statusLiveScript+`</script><script>`+statusInspectorScript+`</script></body>`, 1)
	}
	_, _ = w.Write([]byte(html))
}

func renderDiff(changes []model.Difference) string {
	var b strings.Builder
	for _, change := range changes {
		b.WriteString("<div><b>")
		b.WriteString(template.HTMLEscapeString(change.Field))
		b.WriteString("</b><code>")
		b.WriteString(template.HTMLEscapeString(change.Kind))
		if change.From != "" {
			b.WriteString(" ")
			b.WriteString(template.HTMLEscapeString(change.From))
		}
		if change.To != "" {
			b.WriteString(" → ")
			b.WriteString(template.HTMLEscapeString(change.To))
		}
		b.WriteString("</code></div>")
	}
	return b.String()
}

func replaceNth(value, old, replacement string, occurrence int) string {
	if occurrence < 0 || old == "" {
		return value
	}
	offset := 0
	for current := 0; current <= occurrence; current++ {
		index := strings.Index(value[offset:], old)
		if index < 0 {
			return value
		}
		index += offset
		if current == occurrence {
			return value[:index] + replacement + value[index+len(old):]
		}
		offset = index + len(old)
	}
	return value
}

func renderClientSources(sources []SourceSummary) string {
	if len(sources) == 0 {
		return ""
	}
	limit := len(sources)
	if limit > 8 {
		limit = 8
	}
	var b strings.Builder
	b.WriteString(`<div class="source-summary"><div class="source-summary-title">Who is calling</div><table><thead><tr><th>Source</th><th>User-Agent</th><th>Profile</th><th>Requests</th><th>Last seen</th></tr></thead><tbody>`)
	for _, source := range sources[:limit] {
		ua := source.UserAgent
		if ua == "" {
			ua = "—"
		}
		profile := source.Profile
		if profile == "" {
			profile = "—"
		}
		b.WriteString(`<tr><td class="mono"><button type="button" class="source-filter" style="border:0;background:none;padding:0;color:#245da8;font:inherit;cursor:pointer;text-decoration:underline" data-source="` + template.HTMLEscapeString(source.Source) + `">` + template.HTMLEscapeString(source.Source) + `</button></td><td class="source-ua" title="` + template.HTMLEscapeString(ua) + `">` + template.HTMLEscapeString(ua) + `</td><td>` + template.HTMLEscapeString(profile) + `</td><td>` + strconv.Itoa(source.Count) + `</td><td class="mono">` + template.HTMLEscapeString(source.LastSeen.In(reportLocation()).Format("02 Jan 15:04:05")) + `</td></tr>`)
	}
	b.WriteString(`</tbody></table>`)
	if len(sources) > limit {
		b.WriteString(`<small>showing top ` + strconv.Itoa(limit) + ` of ` + strconv.Itoa(len(sources)) + ` sources</small>`)
	}
	b.WriteString(`</div>`)
	return b.String()
}

func backendLabel(row model.Connection) string {
	if row.ServiceName != "" {
		if row.UpstreamAddr != "" {
			return row.ServiceName + " → " + row.UpstreamAddr
		}
		return row.ServiceName
	}
	if row.UpstreamName != "" {
		return row.UpstreamName
	}
	if row.UpstreamAddr != "" {
		return row.UpstreamAddr
	}
	return "—"
}

func timezoneLabel(snapshot Snapshot) string {
	t := snapshot.GeneratedAt
	if len(snapshot.Recent) > 0 && !snapshot.Recent[0].Timestamp.IsZero() {
		t = snapshot.Recent[0].Timestamp
	}
	return t.In(reportLocation()).Format("MST (UTC-07:00)")
}

func reportLocation() *time.Location {
	return time.Local
}

const statusSourceCSS = `.source-summary{margin:0 0 10px;border:1px solid #bfc6cc;padding:0 8px 6px}.source-summary-title{padding:7px 0 5px;font-weight:bold;font-size:11px;color:#20252b}.source-summary table{min-width:0}.source-summary th,.source-summary td{padding:4px 6px}.source-summary th:first-child,.source-summary td:first-child{padding-left:0}.source-summary th:last-child,.source-summary td:last-child{padding-right:0}.source-summary .source-ua{max-width:360px;overflow:hidden;text-overflow:ellipsis}.source-summary small{margin-top:4px}`

const profileBadgeCSS = `.profile-tool{border-color:#6d79a6;color:#465486}`

const statusLiveScript = `(function(){function refresh(){fetch('/api/snapshot',{cache:'no-store'}).then(function(r){if(!r.ok)throw new Error('snapshot '+r.status);return r.json()}).then(function(s){var coverage=s.evidence||{};var total=s.total||0;var seen=(coverage.tls||0)+(coverage.alpn||0)+(coverage.client_hello||0)+(coverage.ja3||0)+(coverage.ja4||0)+(coverage.http2||0);var percent=total?Math.round(seen/(total*6)*100):0;document.getElementById('summary').textContent=total+' observations · FP coverage '+percent+'% · inspect a row for full evidence';document.getElementById('mode').textContent='live'}).catch(function(){document.getElementById('mode').textContent='reconnecting'})}refresh();setInterval(refresh,5000);if(window.EventSource){var e=new EventSource('/events');e.addEventListener('observation',refresh)}})();`

const statusFilterScript = `(function(){var q=document.getElementById('row-filter'),s=document.getElementById('status-filter'),c=document.getElementById('changes-filter'),out=document.getElementById('filter-count');if(!q||!s||!c)return;function apply(){var needle=q.value.toLowerCase().trim(),klass=s.value,visible=0,total=0;document.querySelectorAll('#rows tr').forEach(function(row){if(row.classList.contains('empty'))return;total++;var text=row.textContent.toLowerCase(),code=(row.querySelector('.status-indicator')||row.querySelector('.status'));var status=code?code.textContent.trim().charAt(0):'';var changes=row.querySelector('.change-count');var ok=(!needle||text.indexOf(needle)>=0)&&(klass==='all'||status===klass)&&(!c.checked||!changes||changes.textContent.trim()!=='—'&&changes.textContent.trim()!=='0');row.hidden=!ok;if(ok)visible++});out.textContent=visible===total?'':visible+' of '+total}q.addEventListener('input',apply);s.addEventListener('change',apply);c.addEventListener('change',apply);document.querySelectorAll('.source-filter').forEach(function(button){button.addEventListener('click',function(){q.value=button.getAttribute('data-source')||'';apply();document.querySelector('.wrap').scrollIntoView({behavior:'smooth',block:'start'});q.focus()})});apply()})();`

const profileFilterScript = `(function(){var p=document.getElementById('profile-filter'),q=document.getElementById('row-filter');if(!p)return;var values={};document.querySelectorAll('#rows .profile').forEach(function(node){var value=node.textContent.trim();if(value&&value!=='—')values[value]=true});Object.keys(values).sort().forEach(function(value){var option=document.createElement('option');option.value=value;option.textContent=value;p.appendChild(option)});function apply(){if(q)q.dispatchEvent(new Event('input'));var wanted=p.value;if(wanted==='all')return;document.querySelectorAll('#rows tr').forEach(function(row){if(row.classList.contains('empty'))return;var profile=row.querySelector('.profile'),value=profile?profile.textContent.trim():'';if(value!==wanted)row.hidden=true});}p.addEventListener('change',apply)})();`

const statusInspectorScript = `(function(){function esc(value){return String(value==null?'—':value).replace(/[&<>"']/g,function(ch){return({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[ch])})}document.querySelectorAll('#rows details[data-observation-id]').forEach(function(details){details.addEventListener('toggle',function(){if(!details.open)return;document.querySelectorAll('#rows details[open]').forEach(function(other){if(other!==details)other.removeAttribute('open')});var id=details.getAttribute('data-observation-id'),target=details.querySelector('.ajax-detail');if(!id||!target||target.getAttribute('data-loaded')==='1')return;target.querySelector('code').textContent='loading…';fetch('/api/connections/'+encodeURIComponent(id),{cache:'no-store'}).then(function(r){if(!r.ok)throw new Error('request '+r.status);return r.json()}).then(function(c){var backend=c.service_name||c.upstream_name||'—';if(c.upstream_addr)backend+=' → '+c.upstream_addr;target.innerHTML='<b>api detail</b><code>'+esc(backend)+' · upstream '+esc(c.upstream_status||'—')+' · request_id '+esc(c.request_id||c.id)+'</code>';target.setAttribute('data-loaded','1')}).catch(function(){target.querySelector('code').textContent='unavailable'})})})})();`

const statusPolishCSS = `body{font-family:"Segoe UI",Arial,Helvetica,sans-serif;color:#111}.brand span,.summary,summary,.detail h4,.detail b,.legend{color:#111}th{color:#111}.timezone{font-size:11px;font-weight:normal}th,td{vertical-align:middle}.wrap td:last-child{text-align:center}.wrap th:nth-child(3),.wrap td:nth-child(3){text-align:center}.wrap th:nth-child(5),.wrap td:nth-child(5),.wrap th:nth-child(6),.wrap td:nth-child(6){text-align:right}.profile,.badge,.indicator{display:inline-block;min-height:18px;padding:2px 5px;border-radius:0;vertical-align:middle;line-height:13px}.device-badge{border-color:#4777c5;color:#245da8}.profile-browser{border-color:#4777c5;color:#245da8}.profile-firefox{border-color:#c26439;color:#9a421e}.profile-safari{border-color:#3d91bd;color:#176b92}.profile-edge{border-color:#2c9b9b;color:#147272}.profile-alternate{border-color:#8967ad;color:#67418b}.profile-webview{border-color:#2e9381;color:#176b5d}.profile-script{border-color:#b17b28;color:#835600}.profile-unknown{border-color:#9aa3ad;color:#59646e}.profile-other{border-color:#7f8790;color:#4f5861}.indicator{border:1px solid #555;background:#fff;color:#111;font:11px ui-monospace,SFMono-Regular,Consolas,monospace;line-height:13px}.method-indicator{font-weight:600}.status-indicator{min-width:3ch;text-align:center}.evidence-indicator{border-color:#111;font-weight:600}.detail{position:absolute;right:0;top:20px;z-index:20;width:680px;max-width:calc(100vw - 32px);min-width:0;margin:0;padding:6px;background:#fff;border:1px solid #555;grid-template-columns:repeat(4,minmax(0,1fr));gap:4px 8px;color:#111}.detail>div{min-width:0}.detail code{display:block;color:#111;white-space:normal;overflow-wrap:anywhere;word-break:break-word;line-height:1.2}.detail-close{position:absolute;right:5px;top:4px;padding:0 3px;border:1px solid #555;background:#fff;color:#111;font:11px "Segoe UI",Arial,sans-serif;cursor:pointer}.legend{margin-top:10px;padding:8px 10px;border-top:1px solid #555;font-size:11px;line-height:1.35}.legend b{color:#111}.legend-item{display:block;margin:0 0 5px}.legend-term{display:inline-block;min-width:112px;margin-right:8px;padding:1px 5px;border:1px solid #555;background:#fff;color:#111;font:11px ui-monospace,SFMono-Regular,Consolas,monospace}`

const statusLegendHTML = `<div class="legend"><div class="legend-item"><code class="legend-term">Evidence</code> outlined transport badges are values observed at the collection point. They are stronger than HTTP claims, but are not impossible to imitate.</div><div class="legend-item"><code class="legend-term">Baseline</code> optional comparison of observed <code>ClientHelloSig</code> with the configured baseline. It is shown only in Inspect: <code>matched</code> means signature and detected profile agree; <code>mismatch</code> means they disagree; <code>unknown</code> means the signature was not in the baseline; <code>—</code> means checking was not possible.</div><div class="legend-item"><code class="legend-term">Profile / UA</code> detected profile and client-declared User-Agent recorded for this request. Both are client claims or heuristics and can be changed by the client.</div><div class="legend-item"><code class="legend-term">TLS / ALPN / SNI</code> transport values observed at the collection point. Empty values are expected after TLS termination or for HTTP-only collection.</div><div class="legend-item"><code class="legend-term">Fingerprints</code> JA3, JA4, ClientHello and HTTP/2 fields are shown only when present in the record. Missing means not observed at this collection point.</div><div class="legend-item"><code class="legend-term">Detect</code> recorded collection/detection point: <code>go-http</code>, <code>go-tls</code>, <code>nginx</code> or another source supplied with the observation.</div></div>`

const statusLegendHTMLNoClassification = `<div class="legend"><div class="legend-item"><code class="legend-term">Evidence</code> outlined transport badges are values observed at the collection point. They are stronger than HTTP claims, but are not impossible to imitate.</div><div class="legend-item"><code class="legend-term">Profile / UA</code> detected profile and client-declared User-Agent recorded for this request. Both are client claims or heuristics and can be changed by the client.</div><div class="legend-item"><code class="legend-term">TLS / ALPN / SNI</code> transport values observed at the collection point. Empty values are expected after TLS termination or for HTTP-only collection.</div><div class="legend-item"><code class="legend-term">Fingerprints</code> optional fields are shown only when supplied by an external source. Missing means not observed at this collection point.</div><div class="legend-item"><code class="legend-term">Detect</code> recorded collection/detection point: <code>go-http</code>, <code>go-tls</code>, <code>nginx</code> or another source supplied with the observation.</div></div>`
