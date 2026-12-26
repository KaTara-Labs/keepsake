# Opening Keepsake for the first time

Keepsake is **not code-signed**. A signature is a paid certificate that tells Windows who made a program. Without one, Windows does not know Keepsake and may warn you the first time you open it. The warning means "I don't know this program", not "I found something bad in it".

This page is for Windows 10 and 11. **Mac coming soon.**

## 1. Get it from the right place

Download Keepsake only from its own page: <https://github.com/KaTara-Labs/keepsake/releases>. We can only vouch for downloads that come straight from our own GitHub page. If someone sent you a copy, or you found it on another site, it's safest to get it from that page instead.

You need two files from the same release:

- `keepsake-…-windows-amd64.zip` (the program; the dots stand for the version number)
- `SHA256SUMS.txt` (the fingerprints)

## 2. Check the fingerprint

A fingerprint (also called a checksum, or SHA-256) is a long code worked out from a file. If even one letter of the file changes, the code is completely different. So if the codes match, you have exactly the file we published.

1. Open the folder with your download in File Explorer.
2. Click in the address bar at the top, type `powershell` and press **Enter**. A window with text opens.
3. Copy this line, paste it there and press **Enter**:

   ```powershell
   Get-FileHash keepsake-*-windows-amd64.zip | Format-List
   ```

4. Open `SHA256SUMS.txt` and find the line that ends in `.zip`. Compare its long code with the one after **Hash**. Capital and small letters don't matter; everything else must be the same.

**If they are different, don't open the file.** Delete it and download it again. If they still differ, please tell us on the download page.

The second line in `SHA256SUMS.txt` is for `keepsake.exe`, the program inside the zip, in case you want to check that too.

A matching fingerprint shows that the file is the one we published. It is not a virus scan.

## 3. Extract the zip first

Don't open Keepsake from inside the zip, and don't keep it in your Downloads folder: that folder is easy to empty by mistake.

1. Right-click the zip and choose **Extract All…**.
2. In the box, type a folder you will keep, such as `C:\Keepsake`, then click **Extract**.
3. Open that folder and double-click `keepsake.exe`.

Already running it from Downloads? Close Keepsake, move its folder somewhere you will keep, and open it from there. Your chats and settings are not affected.

## 4. If Windows says "Windows protected your PC"

This is Microsoft Defender SmartScreen. It shows this for programs it hasn't seen often.

1. Click **More info**.
2. Check that the app is `keepsake.exe`. The publisher says **Unknown publisher**, because Keepsake is not signed.
3. Click **Run anyway**.

Only do this if the fingerprint matched. Windows usually asks just once for each version.

If there is no **Run anyway** button, your PC may be managed by a workplace or school that doesn't allow it. Ask the person who looks after it.

## 5. If Smart App Control blocks it

Some Windows 11 PCs have **Smart App Control** switched on. It is stricter than the warning above: it blocks unsigned programs it doesn't know, there is **no Run anyway button**, and Windows has no way to let just one program through.

To see whether it is on, open **Windows Security › App & browser control › Smart App Control**.

If it is on, Keepsake may not open on that PC for now. The only way round it is to switch Smart App Control off, and that takes its protection away for **every** program, not just Keepsake. We don't suggest doing that only for Keepsake.

If you are thinking about it anyway, know this first: with recent Windows updates you can switch it back on later, but on a PC without them Windows has to be reset or installed again to get it back. Microsoft explains it here: [Smart App Control: frequently asked questions](https://support.microsoft.com/en-us/windows/smart-app-control-frequently-asked-questions-285ea03d-fa88-4d56-882e-6698afdb7003).

## Good to know

- Keepsake doesn't need administrator rights. If Windows asks for an administrator password when you open it, stop and check where your copy came from.
- You never need to switch off your antivirus for Keepsake.
- The source code is open: anyone can read it, or build Keepsake for themselves.
