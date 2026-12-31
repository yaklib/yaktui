use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use ratatui::Frame;
use ratatui::crossterm::event::{self, Event, KeyCode};
use ratatui::layout::{Constraint, Layout};
use ratatui::style::{Color, Modifier, Style};
use ratatui::text::{Line, Span};
use ratatui::widgets::Paragraph;

const ITEMS: usize = 1000;
const PAGE: u32 = 38;
const PER_TICK: u32 = 5;
const FRAME: Duration = Duration::from_nanos(1_000_000_000 / 60);

struct Model {
    values: [u32; ITEMS],
    tick: u32,
    sel: usize,
    top: usize,
}

impl Model {
    fn step(&mut self) {
        self.tick += 1;
        for k in 0..PER_TICK {
            let i = (self.tick * PER_TICK + k * 7) % PAGE;
            self.values[i as usize] =
                self.tick.wrapping_mul(2654435761).wrapping_add(k * 40503) % 1_000_000;
        }
    }

    fn shift(&mut self, d: isize, rows: usize) {
        self.sel = self.sel.saturating_add_signed(d).min(ITEMS - 1);
        self.top = self.top.min(self.sel).max((self.sel + 1).saturating_sub(rows));
    }
}

fn draw(f: &mut Frame, m: &Model) {
    let bar = Style::new()
        .fg(Color::Rgb(255, 255, 255))
        .bg(Color::Rgb(40, 60, 120))
        .add_modifier(Modifier::BOLD);
    let text = Style::new().fg(Color::Rgb(200, 200, 200));
    let sel = Style::new().fg(Color::Rgb(0, 0, 0)).bg(Color::Rgb(255, 200, 80));
    let values = [Color::Rgb(80, 220, 120), Color::Rgb(240, 90, 90)];

    let [head, body, foot] =
        Layout::vertical([Constraint::Length(1), Constraint::Fill(1), Constraint::Length(1)])
            .areas(f.area());
    let title = format!(" bench  tick {:08}  sel {:04}", m.tick, m.sel);
    f.render_widget(Paragraph::new(title).style(bar), head);
    for (row, i) in body.rows().zip(m.top..ITEMS) {
        let v = m.values[i];
        let (base, val) = if i == m.sel {
            (sel, sel)
        } else {
            (text, Style::new().fg(values[(v & 1) as usize]))
        };
        let line = Line::from(vec![
            Span::raw(format!("  {i:04}  item-{i:04}  ")),
            Span::styled(format!("{v:6}"), val),
        ]);
        f.render_widget(Paragraph::new(line).style(base), row);
    }
    f.render_widget(Paragraph::new(" j/k move  s start  q quit").style(bar), foot);
}

fn env(name: &str) -> u32 {
    std::env::var(name).ok().and_then(|v| v.parse().ok()).unwrap_or(0)
}

fn main() -> std::io::Result<()> {
    let mut terminal = ratatui::init();
    let model = Arc::new(Mutex::new(Model { values: [0; ITEMS], tick: 0, sel: 0, top: 0 }));
    let dirty = Arc::new(AtomicBool::new(false));
    let feeding = Arc::new(AtomicBool::new(false));

    terminal.draw(|f| draw(f, &model.lock().unwrap()))?;
    let mut next = Instant::now() + FRAME;
    loop {
        // Block while nothing but input can change the screen.
        let running = feeding.load(Ordering::Acquire);
        let mut redraw = false;
        if !running || event::poll(next.saturating_duration_since(Instant::now()))? {
            if !running && dirty.load(Ordering::Acquire) {
                // The feed ended after the last frame.
            } else {
                match event::read()? {
                    Event::Key(k) => {
                        let rows = terminal.size()?.height as usize - 2;
                        let mut m = model.lock().unwrap();
                        match k.code {
                            KeyCode::Char('q') => break,
                            KeyCode::Char('j') => m.shift(1, rows),
                            KeyCode::Char('k') => m.shift(-1, rows),
                            KeyCode::Char('s') if env("RATE") > 0 => {
                                feeding.store(true, Ordering::Release);
                                let (model, dirty, feeding) =
                                    (model.clone(), dirty.clone(), feeding.clone());
                                std::thread::spawn(move || {
                                    let period = Duration::from_secs(1) / env("RATE");
                                    let mut next = Instant::now();
                                    for _ in 0..env("TICKS") {
                                        next += period;
                                        std::thread::sleep(
                                            next.saturating_duration_since(Instant::now()),
                                        );
                                        model.lock().unwrap().step();
                                        dirty.store(true, Ordering::Release);
                                    }
                                    feeding.store(false, Ordering::Release);
                                });
                            }
                            _ => {}
                        }
                        redraw = true;
                    }
                    Event::Resize(..) => redraw = true,
                    _ => {}
                }
            }
        }
        if Instant::now() >= next {
            redraw |= dirty.swap(false, Ordering::AcqRel);
            next = Instant::now() + FRAME;
        }
        if redraw {
            terminal.draw(|f| draw(f, &model.lock().unwrap()))?;
        }
    }
    ratatui::restore();
    Ok(())
}
