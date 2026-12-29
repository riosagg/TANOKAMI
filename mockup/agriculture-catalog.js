// Generated from go/internal/config/agriculture.json by tools/sync_sensor_catalog.py.
window.TANOKAMI_AGRICULTURE = [
  {"group": "土壌・培地", "types": [
    ["moist","土壌水分","%"],
    ["temp","地温","°C"],
    ["ph","土壌pH","pH"],
    ["ec","土壌EC","µS/cm"],
    ["n","窒素 N","mg/kg"],
    ["p","リン P","mg/kg"],
    ["k","カリウム K","mg/kg"],
    ["salt","土壌塩分（EC由来・参考）","生値"],
    ["soil-tension","土壌水分張力","kPa"],
    ["soil-oxygen","土壌酸素濃度","%"],
    ["soil-redox","土壌酸化還元電位","mV"],
    ["soil-heat-flux","地中熱流量","W/m²"]
  ]},
  {"group": "気象・ハウス環境", "types": [
    ["air-temp","気温","°C"],
    ["air-rh","相対湿度","%"],
    ["co2","二酸化炭素（CO₂）","ppm"],
    ["air-pressure","気圧","hPa"],
    ["wind-speed","風速","m/s"],
    ["wind-direction","風向","°"],
    ["rain","雨量（測定期間）","mm"],
    ["rain-rate","降雨強度","mm/h"],
    ["dew-point","露点温度","°C"],
    ["vpd","飽差（VPD）","kPa"]
  ]},
  {"group": "光・日射", "types": [
    ["illuminance","照度","lx"],
    ["solar-radiation","日射強度","W/m²"],
    ["ppfd","光合成光量子束密度（PPFD）","µmol/m²/s"],
    ["dli","日積算光量（DLI）","mol/m²/d"],
    ["uv-index","紫外線指数","指数"],
    ["sunshine","日照時間","h"]
  ]},
  {"group": "水・灌水・養液", "types": [
    ["water-temp","水温","°C"],
    ["water-level","水位","cm"],
    ["water-flow","流量","L/min"],
    ["water-volume","積算流量","L"],
    ["water-pressure","灌水圧力","kPa"],
    ["water-ph","水・養液pH","pH"],
    ["water-ec","水・養液EC","mS/cm"],
    ["dissolved-oxygen","溶存酸素","mg/L"],
    ["water-orp","水の酸化還元電位","mV"],
    ["turbidity","濁度","NTU"],
    ["water-salinity","水中塩分","g/L"],
    ["nitrate","硝酸態窒素","mg N/L"]
  ]},
  {"group": "作物・生育", "types": [
    ["leaf-temp","葉温","°C"],
    ["leaf-wetness","葉面濡れ時間","min"],
    ["canopy-height","草丈","cm"],
    ["stem-diameter","茎径","mm"],
    ["fruit-diameter","果実径","mm"],
    ["sap-flow","樹液流量","g/h"],
    ["ndvi","植生指数（NDVI）","指数"],
    ["crop-weight","作物・培地の重量","kg"]
  ]},
  {"group": "畜舎・貯蔵・設備", "types": [
    ["ammonia","アンモニア濃度","ppm"],
    ["h2s","硫化水素濃度","ppm"],
    ["oxygen","酸素濃度","%"],
    ["pm25","微小粒子（PM2.5）","µg/m³"],
    ["body-temp","家畜体温","°C"],
    ["animal-weight","家畜体重","kg"],
    ["grain-moisture","穀物水分","%"],
    ["grain-temp","穀温","°C"],
    ["tank-level","タンク残量","%"],
    ["electric-power","消費電力","W"],
    ["door","開閉状態（開=1）","0/1"]
  ]}
];
