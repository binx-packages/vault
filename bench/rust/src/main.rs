// The same work as ../speed.bx, with the crate vaultrs. It has no batches for transit: that
// line is missing.
use serde::{Deserialize, Serialize};
use std::sync::Arc;
use std::time::Instant;
use vaultrs::client::{VaultClient, VaultClientSettingsBuilder};
use vaultrs::kv2;

#[derive(Serialize, Deserialize)]
struct Login {
    user: String,
    password: String,
    host: String,
    port: usize,
}

fn report(what: &str, started: Instant, count: usize, answer: usize) {
    let us = started.elapsed().as_nanos() as f64 / count as f64 / 1000.0;
    println!("{what}|Rust|{us:.4}|{answer}");
}

async fn port_of(client: &VaultClient) -> usize {
    let l: Login = kv2::read(client, "secret", "shop/db").await.unwrap();
    l.port
}

#[tokio::main]
async fn main() {
    let port = std::env::var("BENCH_PORT").unwrap();
    let settings = VaultClientSettingsBuilder::default()
        .address(format!("http://127.0.0.1:{port}"))
        .token("hvs.bench")
        .build()
        .unwrap();
    let client = Arc::new(VaultClient::new(settings).unwrap());
    port_of(&client).await;

    let (at, mut n) = (Instant::now(), 0);
    for _ in 0..10_000 {
        n += port_of(&client).await;
    }
    report("read a secret into a type", at, 10_000, n);

    let login = Login { user: "shop".into(), password: "correct horse battery staple".into(), host: "db.example.qc.ca".into(), port: 5432 };
    let (at, mut n) = (Instant::now(), 0);
    for _ in 0..10_000 {
        n += kv2::set(&*client, "secret", "shop/db", &login).await.unwrap().version as usize;
    }
    report("write a secret", at, 10_000, n);

    let (at, mut n) = (Instant::now(), 0);
    for _ in 0..10_000 {
        let got: Result<Login, _> = kv2::read(&*client, "secret", "gone").await;
        if let Err(vaultrs::error::ClientError::APIError { code: 404, .. }) = got {
            n += 1;
        }
    }
    report("a secret that isn't there", at, 10_000, n);

    let at = Instant::now();
    let mut tasks = Vec::new();
    for _ in 0..32 {
        let client = client.clone();
        tasks.push(tokio::spawn(async move {
            let mut n = 0;
            for _ in 0..2_000 {
                n += port_of(&client).await;
            }
            n
        }));
    }
    let mut n = 0;
    for t in tasks {
        n += t.await.unwrap();
    }
    report("read a secret, 32 at a time", at, 64_000, n);

    let (at, mut n) = (Instant::now(), 0);
    for _ in 0..500 {
        n += kv2::list(&*client, "secret", "menus").await.unwrap().len();
    }
    report("a list of 1,000 names", at, 500, n);
}
