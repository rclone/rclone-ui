{
  apple-sdk_15,
  buildGo127Module,
  glib-networking,
  gst_all_1,
  gtk4,
  gtk4-layer-shell,
  importNpmLock,
  lib,
  libx11,
  makeWrapper,
  nodejs_24,
  pkg-config,
  source,
  stdenv,
  webkitgtk_6_0,
  wrapGAppsHook4,
}:

let
  packageJson = lib.importJSON (source + "/package.json");
  inherit (packageJson) version;
  rcloneVersion = lib.pipe (source + "/go.mod") [
    builtins.readFile
    (lib.splitString "\n")
    (lib.findFirst (lib.hasPrefix "\tgithub.com/rclone/rclone ") (throw "go.mod requires no rclone"))
    (lib.splitString " ")
    lib.last
  ];

  frontend = stdenv.mkDerivation {
    pname = "rclone-ui-frontend";
    inherit version;
    src = source;

    npmDeps = importNpmLock { npmRoot = source; };
    npmRebuildFlags = [ "--ignore-scripts" ];

    nativeBuildInputs = [
      nodejs_24
      importNpmLock.npmConfigHook
    ];

    buildPhase = ''
      runHook preBuild
      npm run build
      runHook postBuild
    '';

    installPhase = ''
      runHook preInstall
      cp -R dist "$out"
      runHook postInstall
    '';
  };
in
buildGo127Module {
  pname = "rclone-ui";
  inherit version;
  src = source;

  vendorHash = "sha256-76FCbUTAkuy/vqsV5ya/x2HVIkKX7l2NXb+XVRWo9e4=";
  subPackages = [ "." ];
  tags = [
    "production"
    "noselfupdate"
  ]
  # The transparent Startup window needs it.
  ++ lib.optionals stdenv.hostPlatform.isDarwin [ "private_mac_apis" ];
  ldflags = [
    "-s"
    "-w"
    "-X github.com/rclone/rclone-ui/core/version.App=${version}"
    "-X github.com/rclone/rclone/fs.Version=${rcloneVersion}"
  ];

  nativeBuildInputs =
    lib.optionals stdenv.hostPlatform.isLinux [
      pkg-config
      wrapGAppsHook4
    ]
    ++ lib.optionals stdenv.hostPlatform.isDarwin [ makeWrapper ];

  buildInputs =
    lib.optionals stdenv.hostPlatform.isLinux [
      glib-networking
      gtk4
      gtk4-layer-shell
      libx11
      webkitgtk_6_0
      # WebKit's page process crashes when GStreamer has no plugins.
      gst_all_1.gst-libav
      gst_all_1.gst-plugins-bad
      gst_all_1.gst-plugins-base
      gst_all_1.gst-plugins-good
    ]
    ++ lib.optionals stdenv.hostPlatform.isDarwin [ apple-sdk_15 ];

  # The app embeds the frontend, compressed by tools/zstdassets. The tool builds here from the
  # main module's vendored packages, so the tools module needs no hash of its own. This is not
  # preBuild, because the vendoring also runs preBuild.
  postConfigure = ''
    mkdir zstdassets
    cp tools/zstdassets/main.go zstdassets/
    go run ./zstdassets -src ${frontend} -dst app/assets/dist
    rm -r zstdassets
  '';

  postInstall =
    lib.optionalString stdenv.hostPlatform.isLinux ''
      mv "$out/bin/rclone-ui" "$out/bin/rcui"
      substitute build/linux/org.rclone.ui.desktop "$out/share/applications/org.rclone.ui.desktop" \
        --replace-fail /usr/bin/rcui "$out/bin/rcui"
      install -Dm644 -t "$out/share/metainfo" build/linux/org.rclone.ui.metainfo.xml
      for size in 32 128 256 512; do
        install -Dm644 "build/linux/icons/''${size}x''${size}.png" \
          "$out/share/icons/hicolor/''${size}x''${size}/apps/org.rclone.ui.png"
      done
      install -Dm644 -t "$out/share/licenses/rclone-ui" LICENSE public/THIRD_PARTY_NOTICES.txt
    ''
    + lib.optionalString stdenv.hostPlatform.isDarwin ''
      app="$out/Applications/Rclone UI.app"
      mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
      mv "$out/bin/rclone-ui" "$app/Contents/MacOS/rcui"
      substitute build/darwin/Info.plist "$app/Contents/Info.plist" --replace-fail @VERSION@ ${version}
      cp build/darwin/icons.icns LICENSE public/THIRD_PARTY_NOTICES.txt "$app/Contents/Resources/"
      printf 'APPL????' > "$app/Contents/PkgInfo"
      # macOS finds the app's bundle from the path that the executable runs from.
      makeWrapper "$app/Contents/MacOS/rcui" "$out/bin/rcui"
    '';

  meta = {
    description = packageJson.description;
    homepage = "https://github.com/rclone/rclone-ui";
    license = lib.licenses.asl20;
    mainProgram = "rcui";
    platforms = [
      "aarch64-darwin"
      "aarch64-linux"
      "x86_64-darwin"
      "x86_64-linux"
    ];
    sourceProvenance = with lib.sourceTypes; [ fromSource ];
  };
}
