# FC 27 Youth Scout

Shows the exact overall and potential of youth players in an EA SPORTS FC 27 manager career: the ones on your scouts' reports, and the ones already in your youth academy.

It watches your save folder and shows each new save a few seconds after you save in the game. It only reads your saves, and it never uploads them.

## Install

1. Download `FC27-Youth-Scout.exe` from the [latest release](https://github.com/Terjand/fc27-youth-scout/releases/latest) and open it.
2. Windows may warn you because the app isn't signed: click **More info**, then **Run anyway**.
3. The app installs itself for your Windows user and adds shortcuts to the desktop and the Start menu. Use those from then on; you can delete the downloaded file.
4. If it doesn't find your saves by itself, click **Browse…** and choose the folder with files starting with `CmMgrC`.

Each time it opens, the app looks for a newer version on GitHub and installs it before showing your players. To turn that off, start it with `-no-update`.

To uninstall, close the app and delete the two shortcuts and these folders:

- `%LocalAppData%\Programs\FC27YouthScout` (the app)
- `%AppData%\FC27YouthScout` (settings, and `update.log` if an update goes wrong)

## Other ways to run it

- `FC27 Youth Scout.html`: open it in Edge or Chrome and choose the folder. It doesn't watch for new saves or update itself.
- `python3 fc27_scout.py <save or folder>`: lists the scout reports in a terminal. Needs the `zstandard` package or the `zstd` command.

## Limits

- An update to the game can change the save format. The app then shows an error until it's updated.
- Potential can change during a career, so the numbers are from the moment you saved.

## Development

The app is in `app/`: Go for watching the folder and updating, `ui.html` for reading saves and showing players.

    cd app
    go test .
    go run . -no-open

To publish a release, push a version tag. GitHub Actions tests it on Windows and Linux, builds the `.exe` and publishes it:

    git tag v1.2.3
    git push origin v1.2.3

This is a fan project with no connection to Electronic Arts. The HTML files include [fzstd](https://github.com/101arrowz/fzstd) by Arjun Barrett (MIT License).
