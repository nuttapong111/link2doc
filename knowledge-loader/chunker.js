// ===== ตัวแบ่งชิ้น (ใช้ร่วมกับเว็บและทดสอบด้วย node) =====
const KL = (() => {
  const MIN = 1500, MAX = 2200;
  const HD = /^(#{1,6}\s|หมวด\s|ส่วนที่\s|มาตรา\s|ข้อ\s*[๐-๙0-9]+|บทที่\s|[๐-๙0-9]+\.\s|\*\*[^*]{2,80}\*\*\s*$)/;
  const isRow = l => /^\s*\|.*\|\s*$/.test(l);
  const isSep = l => /^\s*\|?\s*:?-{3,}:?\s*(\|\s*:?-{3,}:?\s*)*\|?\s*$/.test(l);
  const cells = l => l.trim().replace(/^\|/, '').replace(/\|$/, '').split('|').map(s => s.trim());

  function parse(text, fname) {
    let t = text.replace(/\r\n?/g, '\n').replace(/^﻿/, '');
    let title = '';
    const fm = t.match(/^---\n([\s\S]*?)\n---\n?/);
    if (fm) {
      const m = fm[1].match(/^title\s*:\s*["']?(.+?)["']?\s*$/m);
      if (m) title = m[1].trim();
      t = t.slice(fm[0].length);
    }
    if (!title) { const h = t.match(/^#\s+(.+)$/m); if (h) title = h[1].trim(); }
    if (!title) title = (fname || 'เอกสาร').replace(/\.[^.]+$/, '');
    return { title, body: t.trim() };
  }

  // หาตารางทั้งหมด: [{start, end, header:[lines], rows:[lines]}]
  function tables(lines) {
    const out = [];
    for (let i = 0; i < lines.length - 1; i++) {
      if (isRow(lines[i]) && isSep(lines[i + 1])) {
        let j = i + 2; const rows = [];
        while (j < lines.length && isRow(lines[j])) rows.push(lines[j++]);
        out.push({ start: i, end: j, header: [lines[i], lines[i + 1]], rows });
        i = j - 1;
      }
    }
    return out;
  }

  function detect(body) {
    const lines = body.split('\n');
    const tb = tables(lines);
    const big = tb.reduce((a, t) => Math.max(a, t.rows.length), 0);
    if (big >= 40) return 'list';
    if ((body.match(/\n(?=ลำดับ(ที่)?\s*[๐-๙0-9]+\s*[—–-])/g) || []).length >= 15) return 'seq';
    if ((body.match(/\n(?=(ถาม|คำถาม|Q)\s*[:：.])/g) || []).length >= 8) return 'qa';
    return 'general';
  }

  // แบ่งทั่วไป ตัดตามบรรทัด เลือกตัดที่หัวข้อ ใส่หัวตารางซ้ำเมื่อตารางถูกตัด
  function general(body) {
    const lines = body.split('\n');
    const chunks = []; let cur = []; let len = 0; let tHead = null;
    const flush = () => { const s = cur.join('\n').trim(); if (s) chunks.push(s); cur = []; len = 0; };
    for (let i = 0; i < lines.length; i++) {
      let l = lines[i];
      if (isRow(l) && i + 1 < lines.length && isSep(lines[i + 1])) tHead = [l, lines[i + 1]];
      else if (!isRow(l) && !isSep(l)) tHead = null;
      // บรรทัดเดียวยาวเกิน ตัดตามประโยค/ช่องว่าง
      while (l.length > MAX) {
        let cut = l.lastIndexOf(' ', MAX); if (cut < MAX * 0.5) cut = MAX;
        if (len) flush();
        chunks.push(l.slice(0, cut).trim()); l = l.slice(cut);
      }
      const head = HD.test(l);
      if (len >= MIN && (head || len + l.length > MAX)) {
        flush();
        if (tHead && isRow(l) && !isSep(l) && l !== tHead[0]) { cur.push(...tHead); len += tHead.join('\n').length; }
      } else if (len + l.length > MAX && len > 0) {
        flush();
        if (tHead && isRow(l) && l !== tHead[0]) { cur.push(...tHead); len += tHead.join('\n').length; }
      }
      cur.push(l); len += l.length + 1;
    }
    flush();
    return chunks;
  }

  function list(body) {
    const lines = body.split('\n');
    const tb = tables(lines).sort((a, b) => b.rows.length - a.rows.length)[0];
    const before = lines.slice(0, tb.start).join('\n').trim();
    const after = lines.slice(tb.end).join('\n').trim();
    const hdr = cells(tb.header[0]).map(h => h.replace(/\*\*/g, ''));
    let caption = ''; for (let k = tb.start - 1; k >= 0 && k >= tb.start - 6; k--) { const s = lines[k].trim(); if (s) { caption = s.replace(/^#+\s*/, '').replace(/\*\*/g, ''); break; } }
    const out = [];
    if (before) out.push(...general(before));
    tb.rows.forEach((r, i) => {
      const c = cells(r);
      const body = hdr.map((h, k) => (c[k] && c[k] !== '-' ? `${h || 'คอลัมน์ ' + (k + 1)}: ${c[k]}` : '')).filter(Boolean).join('\n');
      if (body) out.push((caption ? caption + ' — แถวที่ ' + (i + 1) + '\n' : '') + body);
    });
    if (after) out.push(...general(after));
    return out;
  }

  function splitBy(body, re) {
    const parts = body.split(re).map(s => s.trim()).filter(Boolean);
    const out = [];
    parts.forEach(p => (p.length > MAX ? out.push(...general(p)) : out.push(p)));
    return out;
  }

  // คืนค่า {title, mode, chunks:[string with prefix], text (สำหรับส่ง Dify)}
  function build(text, fname, mode) {
    const { title, body } = parse(text, fname);
    const m = mode && mode !== 'auto' ? mode : detect(body);
    let raw;
    if (m === 'list') raw = tables(body.split('\n')).length ? list(body) : general(body);
    else if (m === 'seq') raw = splitBy(body, /\n(?=ลำดับ(?:ที่)?\s*[๐-๙0-9]+\s*[—–-])/);
    else if (m === 'qa') raw = splitBy(body, /\n(?=(?:ถาม|คำถาม|Q)\s*[:：.])/);
    else raw = general(body);
    const n = raw.length;
    const chunks = raw.map((c, i) => `【เอกสาร: ${title}】 (ส่วนต่อ ${i + 1}/${n})\n${c.replace(/#####/g, '# # #')}`);
    return { title, mode: m, chunks, text: chunks.join('\n#####\n') };
  }

  return { build, detect, parse, MIN, MAX };
})();
if (typeof module !== 'undefined') module.exports = KL;
