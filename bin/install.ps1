# Install or update Rclone UI to its latest stable release, or uninstall it. The script block
# keeps the preference variables out of the session that runs iex.
& {
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue'
    if ($env:OS -ne 'Windows_NT') {
        throw 'This installer supports Windows. On macOS or Linux, use install.sh.'
    }

    # Win32_Processor gives the hardware architecture, also when PowerShell runs under emulation.
    $cpu = Get-CimInstance Win32_Processor | Select-Object -First 1
    $arch = switch ($cpu.Architecture) {
        9  { 'x64' }
        12 { 'arm64' }
        default { throw "Unsupported Windows processor architecture: $($cpu.Architecture)" }
    }

    $existing = 'HKCU:', 'HKLM:' | ForEach-Object {
        Get-ItemProperty "$_\Software\Microsoft\Windows\CurrentVersion\Uninstall\org.rclone.ui" -ErrorAction SilentlyContinue
    } | Select-Object -First 1
    $interactive = [Environment]::UserInteractive -and ![Console]::IsInputRedirected -and !$env:CI -and
        !([Environment]::GetCommandLineArgs() -match '^[-/]noni')
    $animated = $Host.UI.SupportsVirtualTerminal -and $ExecutionContext.SessionState.LanguageMode -eq 'FullLanguage' -and
        ![Console]::IsOutputRedirected -and
        !$env:NO_COLOR -and !$env:CI -and $env:TERM -ne 'dumb' -and
        [Console]::WindowWidth -ge 72 -and [Console]::WindowHeight -ge 12
    $esc = [char]27
    $reset = "$esc[0m"
    $bold = "$esc[1m"
    $muted = "$esc[38;5;245m"
    $shadow = "$esc[38;5;239m"
    # The colors of rclone's logo_symbol_color.svg: top, left and right.
    $light = "$esc[38;2;180;227;249m"
    $dark = "$esc[38;2;63;121;173m"
    $blue = "$esc[38;2;112;202;242m"

    function Write-Logo($top, $left, $right, [switch]$first) {
        if (!$first) {
            Start-Sleep -Milliseconds 90
            [Console]::Write("$esc[9A")
        }
        # The placeholders keep this file ASCII, because Windows PowerShell 5 reads a file without a
        # BOM in the ANSI code page.
        $frame = @(
            "  $top      v######v"
            "      v###^  ^###v$esc[25G$reset${bold}Rclone ${blue}UI$reset  ${muted}Installer"
            "  $top    ###      ###$esc[25G${reset}Windows / $arch"
            "  $left  v#####v$top   v###${right}v"
            "  $left ###^^^^^$top  ^##^${right}###"
            "  ${left}###$right    v##v    ^###"
            "  ${left}^##v$right    ^##v   v##^"
            "  $left ^###vvvv${right}^###vv##^"
            "  $left   ^####^$right  ^####^$reset"
        ) -join [Environment]::NewLine
        [Console]::WriteLine($frame.Replace('#', [char]0x2588).Replace('v', [char]0x2584).Replace('^', [char]0x2580))
    }

    function Show-Banner {
        if (!$animated) {
            Write-Host "Rclone UI Installer | Windows / $arch"
            return
        }
        [Console]::Write("$esc[?25l`n")
        Write-Logo $shadow $shadow $shadow -First
        $left = $shadow
        foreach ($right in $shadow, $blue) {
            Write-Logo $light $left $right
            Write-Logo $blue $light $right
            Write-Logo $blue $dark $light
            $left = $dark
        }
        Write-Logo $light $dark $blue
    }

    # The format that writes {0} on line $number of the panel, right of the logo.
    function Get-Line($number) {
        $up = 10 - $number
        "$esc[${up}A$esc[25G$esc[K{0}$reset$esc[${up}B`r"
    }

    function Select-Action {
        if (!$existing) {
            return 'install'
        }
        $installed = "Rclone UI $($existing.DisplayVersion) is already installed."
        if (!$interactive) {
            if (!$animated) {
                Write-Host $installed
            }
            return 'install'
        }
        $actions = 'install', 'uninstall', 'cancel'
        $labels = 'Update / Reinstall', 'Uninstall', 'Cancel'
        if (!$animated) {
            Write-Host "$installed`n1) $($labels[0])`n2) $($labels[1])`n3) $($labels[2])"
            while ($true) {
                switch ((Read-Host 'Choose 1, 2 or 3 [1]').Trim()) {
                    '' { return 'install' }
                    { $_ -in '1', '2', '3' } { return $actions[[int]$_ - 1] }
                }
            }
        }
        [Console]::Write((Get-Line 4) -f $installed)
        [Console]::Write((Get-Line 9) -f "$muted$([char]0x2191)$([char]0x2193) Navigate   Enter Select")
        $choice = 0
        # Read Ctrl+C as a key. Otherwise ReadKey ignores it until the next key.
        [Console]::TreatControlCAsInput = $true
        try {
            :menu while ($true) {
                for ($i = 0; $i -lt 3; $i++) {
                    $text = if ($i -eq $choice) { "$blue$([char]0x276F)  $reset$bold$($labels[$i])" } else { "   $muted$($labels[$i])" }
                    [Console]::Write((Get-Line ($i + 5)) -f $text)
                }
                $key = [Console]::ReadKey($true)
                switch ($key.Key) {
                    { $_ -in 'UpArrow', 'K' } { $choice = ($choice + 2) % 3 }
                    { $_ -in 'DownArrow', 'J' } { $choice = ($choice + 1) % 3 }
                    'Enter' { break menu }
                    { $_ -in 'Escape', 'Q' } { $choice = 2; break menu }
                    'C' {
                        if ($key.Modifiers -band [ConsoleModifiers]::Control) {
                            $choice = 2
                            break menu
                        }
                    }
                }
            }
        } finally {
            [Console]::TreatControlCAsInput = $false
        }
        foreach ($line in 4, 5, 6, 7, 9) {
            [Console]::Write((Get-Line $line) -f '')
        }
        $actions[$choice]
    }

    function Invoke-Step($number, $label, $done, [scriptblock]$action, $file) {
        if (!$animated) {
            Write-Host "$label..."
            & $action
            return
        }
        # Only the animation runs in the background, so a step's errors stop the script as usual.
        $line = Get-Line ($number + 4)
        $spinner = [PowerShell]::Create()
        $finished = $false
        try {
            $null = $spinner.AddScript({
                param($line, $label, $file, $light, $blue, $dark)
                $esc = [char]27
                $trail = @($light, $blue, $blue, $dark)
                $dots = [char[]](0x280b,0x2819,0x2839,0x2838,0x283c,0x2834,0x2826,0x2827,0x2807,0x280f)
                $tick = 0
                $size = ''
                while ($true) {
                    $bar = ''
                    for ($i = 0; $i -lt 12; $i++) {
                        $age = $tick % 16 - $i
                        if ($age -ge 0 -and $age -lt 4) {
                            $bar += $trail[$age] + [char]0x2501
                        } else {
                            $bar += "$esc[38;5;239m" + [char]0x2500
                        }
                    }
                    if ($file -and $tick % 4 -eq 0 -and [IO.File]::Exists($file)) {
                        $size = '  {0} MB' -f [Math]::Floor([IO.FileInfo]::new($file).Length / 1000000)
                    }
                    $dot = $dots[$tick % $dots.Length]
                    [Console]::Write($line -f "$blue$dot  $esc[0m$label  $bar$esc[38;5;245m$size")
                    $tick++
                    Start-Sleep -Milliseconds 90
                }
            }).AddParameters(@{
                line = $line; label = $label; file = $file
                light = $light; blue = $blue; dark = $dark
            })
            $null = $spinner.BeginInvoke()
            & $action
            $finished = $true
        } finally {
            $spinner.Stop()
            $spinner.Dispose()
            if (!$finished) {
                [Console]::Write($line -f "$esc[38;5;203m$([char]0x2717)  ${reset}$stopped")
            }
        }
        [Console]::Write($line -f "$blue$([char]0x2713)  $reset$done")
    }

    function Uninstall-App {
        $dir = "$($existing.InstallLocation)".Trim('"')
        $running = Get-Process rcui -ErrorAction SilentlyContinue |
            Where-Object { $_.Path -and $_.Path.StartsWith("$dir\", 'OrdinalIgnoreCase') }
        if ($running) {
            throw 'Rclone UI is running. Quit it from its tray icon, then run the installer again.'
        }
        $uninstaller = "$($existing.UninstallString)".Trim('"')
        $started = Get-Date
        # The uninstaller starts a copy of itself from the temporary folder and exits at once. It
        # starts in $work, because an elevated process cannot start in a mapped drive.
        $stub = Start-Process -FilePath $uninstaller -ArgumentList '/S' -WorkingDirectory $work -Wait -PassThru
        # An older process can have the stub's ID as its parent ID, because Windows reuses IDs.
        while (Get-CimInstance Win32_Process -Filter "ParentProcessId = $($stub.Id)" | Where-Object CreationDate -gt $started) {
            Start-Sleep -Milliseconds 250
        }
        if (Test-Path -LiteralPath $existing.PSPath) {
            throw 'Rclone UI could not be uninstalled.'
        }
    }

    $asset = "Rclone-UI-windows-$arch-setup.exe"
    $url = "https://github.com/rclone/rclone-ui/releases/latest/download/$asset"
    $work = Join-Path ([IO.Path]::GetTempPath()) ([IO.Path]::GetRandomFileName())
    New-Item -ItemType Directory -Path $work | Out-Null
    try {
        $installer = Join-Path $work $asset
        if ($animated) {
            $encoding = [Console]::OutputEncoding
            [Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)
        }
        Show-Banner
        switch (Select-Action) {
            'install' {
                $stopped = 'Installation stopped'
                Invoke-Step 1 'Downloading' 'Downloaded Rclone UI' {
                    Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile $installer
                } $installer
                Invoke-Step 2 'Verifying' 'Signature verified' {
                    $signature = Get-AuthenticodeSignature -LiteralPath $installer
                    if ($signature.Status -ne 'Valid') {
                        throw "Invalid Rclone UI installer signature: $($signature.StatusMessage)"
                    }
                }
                Invoke-Step 3 'Installing' 'Installation complete' {
                    # /P shows installation progress without the setup wizard.
                    $setup = Start-Process -FilePath $installer -ArgumentList '/P' -Wait -PassThru
                    if ($setup.ExitCode -ne 0) {
                        throw "Rclone UI setup failed with exit code $($setup.ExitCode)."
                    }
                }
                $hint = 'Open Rclone UI from the Start menu.'
                $summary = 'Installed Rclone UI. Open it from the Start menu.'
            }
            'uninstall' {
                $stopped = 'Uninstall stopped'
                Invoke-Step 1 'Uninstalling' 'Rclone UI uninstalled' { Uninstall-App }
                $hint = 'Your settings and remotes are kept.'
                $summary = "Uninstalled Rclone UI. $hint"
            }
            'cancel' {
                $hint = 'Nothing was changed.'
                $summary = $hint
            }
        }
        if ($animated) {
            [Console]::WriteLine("`n  $blue$([char]0x2192)$reset  $hint`n")
        } else {
            Write-Host $summary
        }
    } finally {
        if ($animated) {
            [Console]::Write("$reset$esc[?25h")
            [Console]::OutputEncoding = $encoding
        }
        Remove-Item -LiteralPath $work -Recurse -Force
    }
}
