# Receipt printing

Kipu prints receipts from the browser, with the printer's own driver and no other program. It works with 58 mm and 80 mm thermal printers.

## Set up a register

1. Install the printer's driver, and choose its paper: a 58 mm or 80 mm **roll**, not a fixed length such as 80 x 297 mm, or the printer feeds blank paper after each receipt.
2. Make it the default printer of the computer.
3. In Kipu, open any sale in **Caja > Ventas**, choose the paper width, and print it. The width is saved in that browser, so do this on every register.
4. In the print dialog, set margins to none, scale to 100, and turn headers and footers off. The browser remembers it.

### Print without the dialog

Create a shortcut that opens Chrome or Edge in kiosk printing mode, which sends every receipt straight to the default printer:

```text
chrome.exe --kiosk-printing https://app.example.com
```

Close every window of that browser first: the option has no effect while it is already running. Set up the dialog as in step 4 before using it.

## Cash drawer

The drawer is connected to the printer, and the driver opens it. Look for an option such as *Cash Drawer* or *Peripheral Unit* in the driver's settings, and choose to open it before printing.

The driver cannot tell receipts apart, so a reprint and a sale paid without cash open the drawer too.

## If the printer fails

The sale is stored before its receipt prints, so nothing is lost: find it in **Caja > Ventas** and reprint it. A reprint has the same data as the original and is marked `COPIA`. The browser never tells Kipu whether the paper came out, so Kipu cannot warn about it.

## For developers

- Print only with `printReceipt` in `frontend/src/lib/print-receipt.tsx`. Another way of printing, such as ESC/POS over Web Serial, replaces what it does inside, and no screen changes.
- `Receipt` prints only what `GET /sales/{id}` returns, and `POST /sales` returns the same, so a sale can print without another request.
- A receipt never looks like an electronic invoice. Only `fiscalDocument`, for a document that DIAN accepted, prints a CUFE or CUDE and its QR.
