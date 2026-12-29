# One allowlist for go:embed and the Windows payload freshness check.
function Get-TanokamiReceiverAssets {
    $assets = @('favicon.ico','assistant.css','pages.css','subpages.css','text-scale.css','theme-dark.css',
        'data-management.js','data-management.css','remote-access.js',
        'pdf-text.js','pdf.min.js','pdf.worker.min.js','pdf-cmaps.json','pdf-licenses.txt',
        'weather.js','weather-tools.js','weather.css','dashboard.css','dashboard-metrics.js','dashboard-overview.js','consult-library.js','dashboard-consult.js','dashboard-consult.css',
        'i18n-en.js','i18n.js','api-request.js','assistant.js','escape.js','farm-map.js','field-data.js','live-data.js',
        'llm-live.js','map-store.js','pages.js','sensors-live.js','sensor-pins.js','agriculture-catalog.js','sensor-picker.js','sensor-probe.js','sensor-compatibility.js','wiring-reference.js','sensor-models-data.js','model-picker.js','settings-live.js','text-size.js','trend-view.js',
        'sensor-setup.html','sensor-setup.css','sensor-setup-samples.js','sensor-setup.js',
        'usb-setup.html','usb-setup.css','usb-setup.js','usb-pair.js','usb-ports.js','firmware-update.js','xiao-wifi.js','xiao-licenses.txt',
        'firmware-notices.txt','firmware-source.zip')
    foreach ($page in @('index','history','sensors','devices','alerts','settings','llm')) {
        $assets += "$page.html", "$page-dark.html", "$page-page.js"
    }
    return $assets
}
