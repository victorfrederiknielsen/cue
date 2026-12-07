Changes made after round 2:

- **One key order.** The Job screen's Runs tab puts `[⏎] open` first, then the run's own action, as the top Runs tab does. Fixes Mara 1.
- **A running attach** offers `[⏎] open [x] cancel`, without take over. Fixes Mara 2.
- **WHAT is at most 72 columns.** On a wide screen, the spare width stays at the right edge, so STATUS stays near the title. Fixes Theo 1.
- **The key bars of the Jobs and Runs tabs** leave out `i inbox`, which the header already shows. On a screen narrower than 100 columns, the Jobs tab also leaves out `N new` and `q quit`: both keys still work and `?` lists them. Both bars then fit on one line at 80 columns. Fixes Theo 2.
- **The tab line** has no trailing spaces. Fixes Theo 3.
- **LAST RUN** is the newest run that has ended, so a running job shows one spinner, not two. Fixes Ines 1.
