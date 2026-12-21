# Social preview

`social-preview.png` is the 1280×640 picture GitHub shows when someone shares
the repository. It is uploaded by hand under the repository's **Settings →
General → Social preview**.

To change it, edit `index.html`, then render it from this folder with Chrome
(Chromium works the same way):

```sh
"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" --headless \
  --hide-scrollbars --window-size=1280,640 \
  --screenshot="$PWD/social-preview.png" "file://$PWD/index.html"
```

- The text uses the web UI's Inter font from `web/node_modules`, so run
  `make web-install` first. Without it, the system font is used.
- The screenshot is `docs/screenshots/plugins-dark.png`. When it is retaken,
  check the crop: the `--shot-*` values in `index.html`.
- Upload the new picture again: GitHub keeps its own copy.
