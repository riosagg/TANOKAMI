"""Build the four public pages from the shared guide, screenshots and catalog."""
REPO = "https://github.com/riosagg/TANOKAMI"
PAGES = {
    "guide": ("導入ガイド", "最初はパソコンだけで画面を開けます。土壌計を例に、最初の測定までの手順と、ダッシュボードの各画面の使い方を紹介します。"),
    "sensors": ("対応センサー", "土壌水分や気温など、測りたい項目から機器を探せます。手元にセンサーがあれば、型番や接続方式でも検索できます。"),
    "data": ("測定値の見方", "画面例の土壌水分は32.5%。前日同時刻との差は−0.5ポイント、グラフでは−4.3ポイントです。なぜ違うのでしょうか。"),
}

GUIDE = f"""<section class="reading">
<p><a href="#screens">ダッシュボードの使い方を見る ↓</a></p>
<p class="notice"><a href="#source">ソースコードから試せます</a>。Windows用インストーラーは準備中です。</p>
<h2 id="language">表示言語とAIの回答言語</h2>
<p>初期設定では、ブラウザーの優先言語が日本語なら日本語、それ以外なら英語で開きます。英語で開いたら、［Settings］を開き、［Language］で［日本語］を選びます。</p>
<p>選択は接続先ごとにブラウザーに保存され、次のAI相談から回答言語の指定にも使われます。登録した圃場名や作物名、過去の会話はそのままです。<a href="#screen-settings">設定画面を見る</a></p>
<h2>測定に必要なもの</h2>
<dl class="list">
<div><dt>受信するパソコン</dt><dd>画面例ではWindows 11（x64）を使います。子機の設定には、ChromeかEdgeを使います。</dd></div>
<div><dt>測りたい場所に置くもの</dt><dd>子機になるESP32-C3かS3の開発ボードと、センサー、電源、配線を用意します。ここで使う土壌計にはRS485変換器も必要です。<a href="/sensors/">対応センサーを調べる</a></dd></div>
<div><dt>通信と書き込み</dt><dd>子機を2.4 GHzのWi-Fiにつなぎます。パソコンは同じネットワークなら有線でも使えます。初回の書き込みにはデータ転送用のUSBケーブルが必要です。</dd></div>
</dl>
<details class="source" id="source"><summary>ソースコードから画面を開く</summary>
<p><a href="{REPO}/releases/tag/v1.0.0-beta.3-source.1">ベータ3.1のソースと変更点</a></p>
<p>GitとGo 1.27.5を用意し、ターミナルで次のコマンドを順に実行します。</p>
<pre><code>git clone --branch v1.0.0-beta.3-source.1 --depth 1 https://github.com/riosagg/TANOKAMI.git
cd TANOKAMI/go
go run ./cmd/tanokami -addr 127.0.0.1:8000 -mockup ../mockup -db ./dev.db</code></pre>
<p>ブラウザーで <code>http://127.0.0.1:8000/</code> を開きます。終了時はターミナルで Ctrl+C を押します。</p>
<p>この方法では、操作中のパソコンからだけ画面を開けます。ソース公開版には、子機に書き込むファームウェアの実行ファイルは含まれません。実際に測るには、LANの設定とファームウェアのビルドが必要です。
<a href="{REPO}/blob/main/firmware/README.md">配線とビルドの手順</a></p></details>
<script>
  function revealSource() {{
    if (location.hash === '#source') document.getElementById('source').open = true;
  }}
  addEventListener('hashchange', revealSource);
  revealSource();
</script>
</section>"""

RECEIVED = """<section class="reading finish">
<h2>最初の値が届いたら</h2>
<p>［概要］で子機の名前と最終受信時刻を確かめます。次の測定時刻にもう一度開き、受信時刻が進んでいれば、値が同じでも新しい記録が届いています。</p>
<details><summary>「子機からの受信待ち」が続くとき</summary>
<p>子機の電源と、パソコンで受信機が起動しているかを確認します。子機とパソコンが同じネットワークにあっても、ゲスト用Wi-Fiなどで端末同士の通信を制限していると受信できません。</p>
<p>［子機とセンサー］で子機を選び、［センサー構成の履歴］を開くと、項目を追加した日や取り外した日を確認できます。旧版をお使いの方は、センサーの交換前にベータ3.1を起動してください。更新前の記録には移行時の構成を使います。</p>
<p>記録のある独自項目は、子機から取り外しても残ります。過去の記録があるIDは、別の項目に使い回せません。</p>
<p>ベータ3のDBとバックアップはそのまま使えます。ベータ2や旧HTTP版からの移行は、受信機を停止し、元のDBを残して新しいファイルにコピーします。<a href="https://github.com/riosagg/TANOKAMI/blob/v1.0.0-beta.3-source.1/README.md#beta-31-upgrade">README</a></p>
<p>最終受信時刻が進んでも一部の項目だけ空欄なら、［子機とセンサー］で登録した項目を確認します。配線を見直す前に電源を切ってください。</p></details>
</section>"""

DASHBOARD = """<figure><a href="/images/dashboard.png"><img src="/images/dashboard.png" width="1366" height="815"
alt="概要画面を拡大。ほうれん草の土壌水分32.5%と過去24時間のグラフ"></a>
<figcaption>土壌計1台で7項目を受信した例です。画面には試験用のデータを使っています。</figcaption></figure>"""

DATA = f"""<section class="reading">
{DASHBOARD}
<h2>比べているのは、いつの値？</h2>
<dl class="list">
<div><dt>前日同時刻比<br><strong>−0.5ポイント</strong></dt><dd>5月12日10時15分の土壌水分は32.5%です。前日の同じ時刻は33.0%でした。毎朝、同じ時刻の値を比べたいときは、［最新の測定値］を見ます。</dd></div>
<div><dt>グラフの両端の差<br><strong>−4.3ポイント</strong></dt><dd>［環境の推移］には15分ごとの平均値が並びます。最初の点は前日の10時30分、最後は当日の10時15分です。この23時間45分でどれだけ変わったかを示します。</dd></div>
</dl>
<p>［時系列］では期間や集計間隔を変えられます。水やりの前後を調べるなら短い間隔で、数日間の傾向を比べるなら長めの間隔で見てみましょう。</p>
<h2>空欄とゼロの違い</h2>
<dl class="list">
<div><dt>欠測</dt><dd>その時間に測定値がありません。グラフの空白をゼロや前後の値で埋めることはありません。</dd></div>
<div><dt>非対応</dt><dd>この例では、土壌計が塩分を測れないため「非対応」と表示します。土の塩分がゼロという意味ではありません。</dd></div>
<div><dt>0</dt><dd>測定値としてゼロを受信した記録です。値が不自然に見えるときは、受信時刻やセンサーの状態も確認してください。</dd></div>
</dl>
<h2>測定値を手がかりに、見回る場所を決める</h2>
<p>土壌水分が下がったときは、測った場所や深さ、水やりの記録と照らし合わせます。画面の「未検証」は、測定値の精度をまだ確認していないことを示します。</p>
<p>窒素・リン・カリウムと、対応する土壌計で表示される塩分は、電気伝導度（EC）から求めた参考値として扱います。土壌pHも参考値です。</p>
<p>登録した目安から外れたかどうかはプログラムが判定します。AIには、グラフや手元の資料を使って「変化が大きかった時間に、現地で何を確かめるとよいか」といった相談ができます。水やりや施肥の要否は自動で決めません。</p>
<details class="source"><summary>土壌計から届いた数値の換算例を見る</summary>
<p>8レジスタ仕様の土壌計を使った検算例です。説明書の応答例を入力し、プログラムが期待どおりの値を返すかを確認しました。畑で測った値や、作物ごとの推奨値ではありません。</p>
<table><caption>検算に使った値の一部</caption>
<thead><tr><th scope="col">項目</th><th scope="col">受信値</th><th scope="col">換算結果</th></tr></thead>
<tbody>
<tr><th scope="row">地温</th><td>−35</td><td>−3.5 °C</td></tr>
<tr><th scope="row">土壌水分</th><td>356</td><td>35.6 %</td></tr>
<tr><th scope="row">土壌EC</th><td>800</td><td>800 µS/cm</td></tr>
<tr><th scope="row">土壌pH</th><td>70</td><td>7.0（参考値）</td></tr>
</tbody></table>
<p>地温は符号付きの値として読み、10で割ります。土壌水分とpHも10で割り、ECは受信値をそのまま使います。別の機種では、項目の順番や換算式が異なる場合があります。</p>
<p><a href="https://github.com/riosagg/TANOKAMI/blob/main/firmware/test_vectors.md">通信データと全項目の検算記録を読む</a></p>
</details></section>"""

FINDER = """<div class="finder" hidden>
<label for="query">項目・型番・接続方式で探す</label>
<div class="search"><input id="query" type="search" placeholder="例　SHT31、RS485" aria-controls="models" autocomplete="off">
<button type="button" id="clear">クリア</button></div>
<div class="examples"><button type="button">土壌水分</button><button type="button">気温</button><button type="button">照度</button><button type="button">水温</button></div>
<p role="status" id="result"></p></div>"""

SELECTION = """<p class="notice">実機での確認が済んでいない機種も含みます。購入前に、型番、出力方式、電源、必要な変換器を説明書で確認してください。</p>
<h2>機器を選ぶときの目安</h2>
<p>ハウスの気温と湿度を記録するなら、両方を測れる温湿度計を選べます。光の変化も知りたい場合は、照度計を加えます。</p>
<p>子機1台に登録できる読み取り設定は最大16枠です。複数の項目を測れる機器では、記録したい項目だけを選べます。同時に使える組み合わせは、端子や通信アドレスによって変わります。</p>"""

CSS = """
.site-nav .links a{display:inline-flex;align-items:center;padding:7px 0;min-height:42px;white-space:nowrap}
.site-nav .links a[aria-current]{text-decoration:underline;text-decoration-color:#dc9729;text-decoration-thickness:3px;text-underline-offset:9px}
.site-nav .brand{flex-shrink:0}
.site-nav .links{gap:clamp(14px,2.6vw,34px)}
.reading{width:min(820px,87%);margin:0 auto;padding:12px 0 36px;overflow-wrap:anywhere}
.reading h1{font-size:clamp(30px,4vw,44px);margin:0 0 12px}
.reading:first-child{padding:56px 0 18px}
.reading h2{margin:1.65em 0 .6em;font-size:clamp(21px,3vw,28px);text-wrap:pretty}
.reading h2:first-child{margin-top:0}
.reading p+p,.reading figure,.reading details.source,.finish details{margin-top:1.2em}
.reading figure:first-child{margin-top:0}
.reading pre{padding:18px;background:var(--mist);border-radius:12px;white-space:pre-wrap;overflow-wrap:anywhere;letter-spacing:0;line-height:1.7}
.reading table{border-collapse:collapse;width:100%;margin:20px 0;text-align:left;font-size:clamp(13px,3.5vw,16px)}
.reading th,.reading td{padding:10px 4px;border-bottom:1px solid var(--rule)}
.reading caption{text-align:left;font-size:14px;color:var(--leaf);padding-bottom:6px}
.reading thead{background:var(--mist)}
.reading .list{margin:0 0 1.4em}
.reading .list div{display:grid;grid-template-columns:31% 1fr;gap:15px;border-bottom:1px solid var(--rule);padding:17px 0}
.list dt{font-weight:700}.list dd{margin:0;color:var(--text)}.list strong{font-size:1.23em;color:var(--leaf)}
.reading dd a{display:block;margin-top:6px}
.reading dd a,.reading p a,.reading>a,.screen .more{color:var(--leaf);font-weight:700}
.screen .more{display:inline-block;margin-top:18px}
.reading .notice{margin:0;background:var(--mist);border-left:4px solid #e3ad48;padding:14px 18px;font-size:15px}
.reading p+.notice{margin-top:16px}
.steps .guide{padding-top:24px}
.reading.finish{padding-top:54px}
.reading .source{border-top:1px solid var(--rule)}
.reading details p{padding:0 0 16px}
.reading details p+p{margin-top:0}
.reading .panel{width:100%;max-height:none;box-shadow:none;border-radius:0;margin:0}
.reading .panel .body{padding:0}
.reading .panel .caution{margin:16px 0}
.reading .panel .models li{display:grid;gap:2px 12px;grid-template-columns:2fr 1fr}
.reading .panel .models small{grid-column:1/-1}
.reading .panel .models li span{text-align:right}
.reading [hidden]{display:none!important}
.finder{margin:22px 0 16px}
.finder label{font-weight:700;display:block;margin-bottom:6px}
.search,.examples{display:flex;gap:9px}
.finder input{font:inherit;min-width:0;flex:1;border:1px solid #8faaa0;border-radius:10px;background:white;padding:10px 14px;color:var(--pine)}
.finder input:focus{outline:3px solid #a9591c;outline-offset:2px}
.finder button{color:var(--pine);background:var(--mist);padding:6px 16px;border:0;cursor:pointer;border-radius:24px;font:inherit;font-size:14px;min-height:40px}
.finder .search button{background:var(--pine);color:white;padding-inline:21px}
.finder button:hover{background:var(--leaf);color:white}
.examples{margin:12px 0 20px;flex-wrap:wrap}
.finder p{font-weight:700;color:var(--leaf)}
.routes{width:var(--measure);margin:0 auto;display:grid;grid-template-columns:repeat(3,1fr);gap:4%;padding:52px 0;border-bottom:1px solid var(--rule)}
.routes a{border-top:2px solid var(--leaf);text-decoration:none;padding:18px 0 6px}
.routes strong{display:flex;align-items:center;justify-content:space-between;gap:10px;font-size:20px}
.routes strong:after{content:'→';color:var(--leaf)}
.routes a:hover strong{text-decoration:underline;text-underline-offset:5px}
.routes span{display:block;font-size:15px;color:var(--text);margin-top:6px}
.routes.bottom{grid-template-columns:repeat(2,1fr);border-bottom:0}
@media(max-width:850px){
 .site-nav .links a:not(.button):not(:first-child){display:inline-flex}
 .site-nav .links{font-size:14px}
}
@media(max-width:740px){
 .site-nav{height:auto;flex-direction:column;align-items:flex-start;gap:4px;padding:15px 0 5px}
 .site-nav .links{width:100%;gap:4px;justify-content:space-between;font-size:clamp(12px,3.4vw,15px);letter-spacing:0;flex-wrap:wrap}
 .site-nav .brand{font-size:19px;gap:8px}.site-nav .brand img{width:32px}
 .routes,.routes.bottom{grid-template-columns:1fr;gap:20px;padding:32px 0}
 .routes a{padding-top:12px}.routes span{margin-top:2px}
 .reading{font-size:15px}.reading:first-child{padding:32px 0 12px}
 .reading .list div{grid-template-columns:1fr;gap:6px}
 .list dt br{display:none}.list strong{display:block}
 .reading .panel .models li{display:block}.reading .panel .models li span{text-align:left}
 .examples{gap:6px}.examples button{padding:6px 10px;font-size:13px}
 .finder .search button{padding-inline:14px}.finder input{font-size:16px;padding:8px}
}
"""

SEARCH = r"""<script>
(() => {
  const english = document.documentElement.lang === 'en';
  const profiles = n => english ? n + (n === 1 ? ' profile' : ' profiles') : n + '通り';
  const finder = document.querySelector('.finder');
  const input = document.getElementById('query');
  const result = document.getElementById('result');
  const clean = text => text.normalize('NFKC').toLowerCase().replace(/[\s・‐‑–−-]/g, '');
  const groups = Array.from(document.querySelectorAll('#models details'), section => ({
    section, count: section.querySelector('summary span'),
    rows: Array.from(section.querySelectorAll('li'), li => ({li, text: clean(li.textContent)}))
  }));
  let browsing = null;
  function update() {
    const words = input.value.trim().split(/\s+/).map(clean).filter(Boolean);
    const filtering = words.length > 0;
    if (filtering && !browsing) browsing = groups.map(g => g.section.open);
    let total = 0;
    groups.forEach(({section, count, rows}, index) => {
      let found = 0;
      for (const {li, text} of rows) {
        li.hidden = !words.every(word => text.includes(word));
        if (!li.hidden) found++;
      }
      count.textContent = profiles(found);
      section.hidden = !found;
      if (filtering) section.open = found > 0;
      else if (browsing) section.open = browsing[index];
      total += found;
    });
    if (!filtering) browsing = null;
    const noMatch = english ? 'No matches. Try a shorter term or part of a model number.' :
      '一致する機器がありません。項目名を短くするか、型番の一部で探してください。';
    result.textContent = !filtering ? '' : total ? profiles(total) + (english ? ' found' : '見つかりました') : noMatch;
  }
  input.addEventListener('input', update);
  finder.querySelectorAll('button').forEach(button => {
    button.addEventListener('click', () => {
      input.value = button.id === 'clear' ? '' : button.textContent;
      update();
      if (!input.value) input.focus();
    });
  });
  finder.hidden = false;
  update();
})();
</script>"""

ROUTES = {
    "guide": "必要な機器をそろえ、最初の1台をつなぐ",
    "sensors": "測りたい項目や型番から機器を探す",
    "data": "前日との差やグラフの空白を読み解く",
}


def between(text, start, end):
    return text[text.index(start):text.index(end, text.index(start))]


def navigation(home, current):
    brand = between(home, '<a href="#top" class="brand">', "</a>") + "</a>"
    brand = brand.replace('href="#top"', 'href="/"').replace('"images/', '"/images/')
    links = ['<a href="/#features">できること</a>']
    for key in ("sensors", "data", "guide"):
        state = ' aria-current="page"' if key == current else ""
        links.append(f'<a href="/{key}/"{state}>{PAGES[key][0]}</a>')
    return f'<nav class="site-nav" aria-label="サイト内">{brand}<div class="links">{"".join(links)}</div></nav>'


def related(current):
    links = "".join(f'<a href="/{key}/"><strong>{PAGES[key][0]}</strong><span>{label}</span></a>'
                    for key, label in ROUTES.items() if key != current)
    attrs = 'class="routes bottom"' if current else 'class="routes" id="start"'
    return f'<div {attrs}>{links}</div>'


def catalog(home):
    # Both views use the generated firmware catalog verbatim.
    parts = ['<section class="reading">']
    for key in ("models", "types", "connections"):
        block = between(home, f'<dialog class="panel" id="{key}"', "</dialog>")
        parts.append(between(block, "<h2 ", "</h2>") + "</h2>")
        content = block[block.index('<div class="body">'):]
        if key == "models":
            content = content[:content.index('<p class="caution">')] + "</div>"
            parts.append(FINDER)
        parts.append(f'<div class="panel" id="{key}">{content}</div>')
        if key == "models":
            parts.append(SELECTION)
    parts.append(f'<a href="{REPO}/blob/main/firmware/SENSOR_MODELS.md">型番別の配線と仕様書</a></section>')
    return "".join(parts) + SEARCH


def edition(home):
    """Keep the guide steps and the two catalogs identical on both sites."""
    guide = between(home, '<section class="guide"', '<section id="help">')
    # The footer and image viewer are shared. The catalog dialogs belong to the landing page.
    footer = between(home, "<footer>", '<dialog class="panel"')
    nav = between(home, "<nav ", "</nav>") + "</nav>"
    landing = home.replace(nav, navigation(home, "")).replace(guide, related(""))
    landing = landing.replace('href="#start"', 'href="/guide/"').replace('href="#sensors"', 'href="/sensors/"')
    landing = landing.replace('href="#connect"', 'href="/guide/#connect"')
    landing = landing.replace('<!-- reading-guide -->', '<a class="more" href="/data/">この画面の読み方を見る →</a>')
    landing = landing.replace("</style>", CSS + "</style>")
    landing = landing.replace("</head>", '<link rel="alternate" type="text/markdown" href="/index.md">\n</head>')
    yield "index.html", landing
    guide = guide.replace('"images/', '"/images/').replace('href="#help"', 'href="/#help"')
    guide = guide.replace("Windows用インストーラーは準備中です。配布開始後の手順", "Windows用インストーラーの配布開始後の手順")
    steps, tour_start, tour = guide.partition('<section class="tour"')
    guide = GUIDE + '<div class="steps">' + steps + '</div>' + RECEIVED + tour_start + tour
    body = {"guide": guide, "sensors": catalog(home), "data": DATA}
    for key, (title, description) in PAGES.items():
        header = home[:home.index("<title>")].replace('"images/', '"/images/')
        header += f"<title>{title}｜TANOKAMI</title>\n"
        header += f'<meta name="description" content="{description}">\n'
        header += between(home, "<style>", "</style>") + CSS + '</style></head><body id="top">'
        intro = f'<div class="reading"><h1>{title}</h1><p>{description}</p></div>'
        main = "<main>" + intro + body[key] + related(key) + "</main>"
        yield key + "/index.html", header + navigation(home, key) + main + footer + "</body></html>"


def references(site):
    summary = ("TANOKAMI（タノカミ）は、畑やハウスのセンサーの測定値を手元のパソコンに保存し、"
               "変化をグラフで確認できる無料のオープンソースソフトウェアです。ダッシュボードは日本語と英語に対応しています。")
    links = "".join(f"- [{title}]({site}{key}/)　{desc}\n" for key, (title, desc) in PAGES.items())
    links += f"- [ダッシュボードの使い方]({site}guide/#screens)\n"
    links += f"- [よくある質問]({site}#help)\n"
    links += f"- [ソースコードと開発手順]({REPO})\n- [セキュリティ報告]({REPO}/blob/main/SECURITY.md)\n"
    intro = f"# TANOKAMI\n\n> {summary}\n\n"
    yield "llms.txt", intro + f"## 資料\n\n- [概要]({site}index.md)\n" + links
    yield "index.md", intro + f"""[公式サイト]({site})

## 導入

現在はソース公開版です。Windows用インストーラーは準備中です。
［設定］→［更新間隔と表示］で表示言語を選ぶと、次のAI相談から回答言語の指定にも使われます。
子機がなくてもダッシュボードを開けます。新しいWi-Fi子機のUSB書き込みは、手元の受信機のダッシュボードで行います。

## 測定と記録

子機1台につき読み取り設定は最大16枠です。機種や用途に合わせて42通りの設定を用意しています。
露点などの計算値を含めて59項目を扱える設計です。多くの項目はまだ実機で確認していません。購入前に型番と出力方式を確認してください。

欠測はゼロで埋めません。土壌計の窒素・リン・カリウムと塩分はEC由来の参考値、土壌pHも参考値です。
測定履歴はCSVで書き出せます。AI相談は任意です。回答と資料検索を手元のパソコンで行えば、測定値や資料を外部に送らずに使えます。
水やりや施肥の要否は自動判定しません。

## 関連資料

{links}"""
