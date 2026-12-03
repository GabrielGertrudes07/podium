#!/usr/bin/env bash
# Só para os testes dos instaladores: monta um repositório mínimo com um Electron.app de mentira (mesma estrutura do
# real: Info.plist com as chaves de câmera/microfone/Bluetooth, executável "Electron", ícone, default_app.asar).
# esqueleto_repo RAIZ_REAL DESTINO
esqueleto_repo() {
  local real="$1" r="$2"
  mkdir -p "$r/scripts/lib" "$r/bin" "$r/app/dist" "$r/app/electron" "$r/app/build" "$r/daemon"
  cp "$real/scripts/instalar.sh" "$real/scripts/instalar-app-mac.sh" "$r/scripts/"
  cp "$real/scripts/lib/instalacao.sh" "$r/scripts/lib/"
  cp "$real/daemon/go.mod" "$r/daemon/go.mod"
  cp "$real/app/package.json" "$r/app/package.json"
  cp "$real/app/build/Podium.icns" "$r/app/build/Podium.icns"
  cp "$real"/app/build/trayTemplate*.png "$r/app/build/" # barra de menus (plano 241): o instalador copia os ícones para o .app
  cp "$real"/app/electron/*.cjs "$r/app/electron/"
  echo '<html>ok</html>' > "$r/app/dist/index.html"
  local e="$r/app/node_modules/electron/dist/Electron.app/Contents"
  mkdir -p "$e/MacOS" "$e/Resources" "$e/Frameworks"
  printf '#!/bin/sh\necho electron\n' > "$e/MacOS/Electron"; chmod +x "$e/MacOS/Electron"
  echo x > "$e/Resources/electron.icns"; echo x > "$e/Resources/default_app.asar"
  cat > "$e/Info.plist" <<'PL'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleExecutable</key><string>Electron</string>
<key>CFBundleIconFile</key><string>electron.icns</string>
<key>CFBundleIdentifier</key><string>com.github.Electron</string>
<key>CFBundleName</key><string>Electron</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleShortVersionString</key><string>45.5.0</string>
<key>CFBundleVersion</key><string>45.5.0</string>
<key>ElectronAsarIntegrity</key><dict><key>Resources/default_app.asar</key><dict><key>algorithm</key><string>SHA256</string></dict></dict>
<key>NSCameraUsageDescription</key><string>This app needs access to the camera</string>
<key>NSMicrophoneUsageDescription</key><string>This app needs access to the microphone</string>
<key>NSBluetoothAlwaysUsageDescription</key><string>This app needs access to Bluetooth</string>
<key>NSBluetoothPeripheralUsageDescription</key><string>This app needs access to Bluetooth</string>
<key>NSAudioCaptureUsageDescription</key><string>This app needs access to audio capture</string>
</dict></plist>
PL
}
