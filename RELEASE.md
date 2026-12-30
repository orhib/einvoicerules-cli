`invo usage` reads the new address `/v1/account/usage`; the old one is gone, so update from 2.0.0.

**The tool is now called `invo`** (the product was renamed to InvoLayer, https://involayer.com). It replaces `eir`, which called an address that no longer answers.

- The command is `invo`, the key variable `INVO_KEY`, the saved key lives in the folder `invo` of your config folder: run `invo login` once.
- It calls `https://api.involayer.com`.
- To remove the old tool, delete the file `eir` from the folder it was installed in (`~/.local/bin` by default).

Install or update on Linux and macOS:

```sh
curl -fsSL https://involayer.com/install.sh | sh
```

On Windows, in PowerShell:

```powershell
irm https://involayer.com/install.ps1 | iex
```

Or download the file for your system below, rename it to `invo` and put it in a folder in your PATH.
