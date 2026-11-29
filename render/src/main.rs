//! Сервис render для AniDale: серверная отрисовка отдельных блоков страницы на Dioxus по gRPC
//! (proto/render/v1/render.proto).
//!
//! Данные и права — на стороне Go-сервера: сюда приходит уже готовое к показу содержимое, обратно уходит
//! HTML-фрагмент. Состояния нет, базу сервис не видит.
//!
//! Окружение:
//!   RENDER_ADDR   адрес gRPC, по умолчанию 127.0.0.1:50053 — только локальная машина

mod article;
mod post;
mod release;

use tonic::{Request, Response, Status};

pub mod pb {
    tonic::include_proto!("render.v1");
}

use pb::render_server::{Render, RenderServer};

struct Service;

#[tonic::async_trait]
impl Render for Service {
    async fn post(&self, request: Request<pb::PostCard>) -> Result<Response<pb::Fragment>, Status> {
        let card = request.into_inner();
        // Dioxus рендерит синхронно; карточка маленькая, но уводим работу с потоков tokio
        let html = tokio::task::spawn_blocking(move || post::render(card))
            .await
            .map_err(|e| Status::internal(e.to_string()))?;
        Ok(Response::new(pb::Fragment { html }))
    }

    async fn release(&self, request: Request<pb::ReleaseCard>) -> Result<Response<pb::Fragment>, Status> {
        let card = request.into_inner();
        let html = tokio::task::spawn_blocking(move || release::render(card))
            .await
            .map_err(|e| Status::internal(e.to_string()))?;
        Ok(Response::new(pb::Fragment { html }))
    }

    async fn article(&self, request: Request<pb::ArticleCard>) -> Result<Response<pb::Fragment>, Status> {
        let card = request.into_inner();
        let html = tokio::task::spawn_blocking(move || article::render(card))
            .await
            .map_err(|e| Status::internal(e.to_string()))?;
        Ok(Response::new(pb::Fragment { html }))
    }
}

#[tokio::main]
async fn main() -> Result<(), Box<dyn std::error::Error>> {
    let addr = std::env::var("RENDER_ADDR").unwrap_or_else(|_| "127.0.0.1:50053".into()).parse()?;
    eprintln!("render слушает {addr}");
    tonic::transport::Server::builder()
        .add_service(RenderServer::new(Service))
        .serve_with_shutdown(addr, async {
            let _ = tokio::signal::ctrl_c().await;
        })
        .await?;
    Ok(())
}
