"""Assemble the Cloudflare Pages edition from the standalone GitHub Pages HTML."""
REPO = "https://github.com/riosagg/TANOKAMI"
PAGES = {
    "guide": ("導入ガイド", "まずはパソコンだけで試せます。子機をつなぐときは、ダッシュボードからUSBで書き込みます。"),
    "sensors": ("対応センサー", "測りたい項目から機器を探せます。購入前に、型番と出力方式、必要な変換器を確認してください。"),
    "data": ("検証データ", "土壌計から届いた数値を、地温や土壌水分に換算する手順と、表示の見方を紹介します。"),
}

GUIDE = """<section class="reading">
<h2>ソースから受信機を起動する</h2>
<p>現在は開発者向けのソース公開版です。GitとGo 1.27.5を用意し、ターミナルで次のコマンドを順番に実行します。</p>
<pre><code>git clone --branch v1.0.0-beta.1-source https://github.com/riosagg/TANOKAMI.git
cd TANOKAMI/go
go run ./cmd/tanokami -addr 127.0.0.1:8000 -mockup ../mockup -db ./dev.db</code></pre>
<p>ブラウザーで <code>http://127.0.0.1:8000/</code> を開きます。子機が0台でも概要画面が表示されます。終了するときはターミナルで Ctrl+C を押します。</p>
<p>この起動方法では、操作中のパソコンからだけ画面を開けます。実際に測るには、受信機のLAN設定と、子機用のファームウェアが必要です。ソース版には書き込み用のバイナリは含まれません。</p>
<p><a href="/sensors/">対応センサーを探す</a>　<a href="https://github.com/riosagg/TANOKAMI/blob/main/firmware/README.md">基板別の配線とビルド手順</a></p>
</section>"""

DATA = """<section class="reading">
<h2>土壌計の応答を換算する</h2>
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
<h2>グラフを読むときに</h2>
<p>測定できなかった時間は空白です。値がゼロだった時間と区別し、欠けた部分を推測で埋めません。</p>
<p>この土壌計の窒素・リン・カリウムと塩分は、ECから求めた参考値として扱います。土壌pHも参考値です。これらの値だけで水やりや施肥の要否を判定することはありません。</p>
<figure><a href="/images/dashboard.png"><img src="/images/dashboard.png" alt="ほうれん草を例にした7項目の模擬データと24時間の推移"></a>
<figcaption>表示例には模擬データを使っています。上の換算テストとは別の例です。</figcaption></figure>
</section>"""

CSS = """
.reading{width:min(760px,87%);margin:0 auto;padding:36px 0}
.reading:first-child{padding:56px 0 12px}
.reading h2{margin:1.8em 0 .6em;font-size:clamp(21px,3vw,28px)}
.reading h2:first-child{margin-top:0}
.reading p+p,.reading figure{margin-top:1em}
.reading img{width:100%;height:auto;border:1px solid var(--rule);border-radius:14px}
.reading pre{padding:18px;background:var(--mist);border-radius:12px;white-space:pre-wrap;overflow-wrap:anywhere}
.reading table{border-collapse:collapse;width:100%;margin:24px 0;text-align:left;font-size:clamp(13px,3.5vw,16px)}
.reading th,.reading td{padding:10px 4px;border-bottom:1px solid var(--rule)}
.reading caption{text-align:left;font-size:14px;color:var(--leaf);padding-bottom:6px}
.reading thead{background:var(--mist)}
.reading .panel{width:100%;max-height:none;box-shadow:none;border-radius:0;margin:0}
.reading .panel .body{padding:0}
.reading a,.jump a{display:inline-block}
.reading:last-child,.guide:last-child{padding-bottom:60px}
@media(max-width:600px){.reading:first-child{padding-top:32px}}
"""


def between(text, start, end):
    return text[text.index(start):text.index(end, text.index(start))]


def edition(home):
    """Keep the guide steps and the two catalogs identical on both sites."""
    guide = between(home, '<section class="guide"', '<section id="help">')
    nav = between(home, '<nav ', '<div class="links">')
    footer = between(home, '<footer>', '</footer>')
    links = "".join(f'<a href="/{key}/">{title}</a>' for key, (title, _) in PAGES.items())
    footer = footer.replace("</strong>", "</strong>" + links) + "</footer>"
    landing = home.replace(between(home, "<footer>", "</footer>") + "</footer>", footer)
    landing = landing.replace('href="#start"', 'href="/guide/"')
    landing = landing.replace('href="#sensors"', 'href="/sensors/"')
    landing = landing.replace(guide, '<div id="start" class="inner"><p class="jump" id="connect">'
                              '<a href="/guide/">最初の1台をつなぐ</a>　'
                              '<a href="/sensors/">対応センサー</a>　<a href="/data/">検証データ</a></p></div>')
    landing = landing.replace("</head>", '<link rel="alternate" type="text/markdown" href="/index.md">\n</head>')
    yield "index.html", landing
    sensors = '<section class="reading"><p>子機1台の読み取り設定は最大16枠です。機種と用途に合わせて、必要な項目を選びます。</p>'
    for key in ("types", "models", "connections"):
        block = between(home, f'<dialog class="panel" id="{key}"', "</dialog>")
        heading = between(block, "<h2 ", "</h2>") + "</h2>"
        sensors += heading + '<div class="panel">' + block[block.index('<div class="body">'):] + '</div>'
    sensors += f'<p><a href="{REPO}/blob/main/firmware/SENSOR_MODELS.md">型番別の配線と仕様書</a></p></section>'
    guide = guide.replace('"images/', '"/images/').replace('href="#help"', 'href="/#help"')
    body = {"guide": GUIDE + guide, "sensors": sensors, "data": DATA}
    for key, (title, description) in PAGES.items():
        header = home[:home.index("<title>")] + f"<title>{title}｜TANOKAMI</title>\n"
        header += f'<meta name="description" content="{description}">\n'
        header += between(home, "<style>", "</style>") + CSS + '</style></head><body id="top">'
        header += nav.replace('href="#top"', 'href="/"').replace("ページ内", "サイト内")
        header += '<a href="/">トップへ戻る</a></nav>'
        intro = f'<div class="reading"><h1>{title}</h1><p>{description}</p></div>'
        yield key + "/index.html", header + "<main>" + intro + body[key] + "</main>" + footer + "</body></html>"


def references(site):
    summary = ("TANOKAMI（タノカミ）は、畑やハウスのセンサーの測定値を手元のパソコンに保存し、"
               "変化をグラフで確認できる無料のオープンソースソフトウェアです。")
    links = "".join(f"- [{title}]({site}{key}/)　{desc}\n" for key, (title, desc) in PAGES.items())
    links += f"- [ソースコードと開発手順]({REPO})\n- [セキュリティ報告]({REPO}/blob/main/SECURITY.md)\n"
    intro = f"# TANOKAMI\n\n> {summary}\n\n"
    yield "llms.txt", intro + f"## 資料\n\n- [概要]({site}index.md)\n" + links
    yield "index.md", intro + f"""[公式サイト]({site})

## 導入

現在はソース公開版です。Windows用インストーラーは準備中です。
子機がなくてもダッシュボードを開けます。新しいWi-Fi子機のUSB書き込みは、手元の受信機のダッシュボードで行います。

## 測定と記録

子機1台につき読み取り設定は最大16枠です。機種・用途別に42通りの設定があり、計算値を含む59項目を扱えます。
すべての機種を実機で検証したわけではありません。型番と出力方式を確認してください。

欠測はゼロで埋めません。土壌計の窒素・リン・カリウムと塩分はEC由来の参考値、土壌pHも参考値です。
測定履歴はCSVで書き出せます。AI相談は任意です。回答と資料検索を手元のパソコンで行えば、測定値や資料を外部に送らずに使えます。
水やりや施肥の要否は自動判定しません。

## 関連資料

{links}"""
