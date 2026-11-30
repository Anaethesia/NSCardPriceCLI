# 海螺 (hailuo)

## 接口列表

| 用途 | URL |
|---|---|
| 查询单张卡带价格 | `https://hailuo.dwzjd.com/api/product/detail/{game_id}` |
| 所有卡带名称 / game id 列表 | `https://hailuo.dwzjd.com/api/products` |
| 全量商品（**唯一还带售价的接口**） | `https://hailuo.dwzjd.com/api/home/products` |

**无需 token / 登录态**：详情与列表接口都可直接用小程序请求头匿名访问。

## 公共请求头

```
cb-lang: zh-CN
appid: wx7f7b845076caaf81
user-agent: Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/132.0.0.0 Safari/537.36 MicroMessenger/7.0.20.1781(0x6700143B) NetType/WIFI MiniProgramEnv/Windows WindowsWechat/WMPF WindowsWechat(0x63090a13) UnifiedPCWindowsWechat(0xf2541939) XWEB/19841
xweb_xhr: 1
form-type: routine
content-type: application/json
accept: */*
```

## 1. 单张卡带价格（detail）

- URL: `https://hailuo.dwzjd.com/api/product/detail/{game_id}`
- 方法: GET
- 关键响应字段（`data.storeInfo` 内）: `out_diff`（回收扣减）、`out_recycle`（=0 表示不回收）、`cate_id`（1=Switch，41=Switch 2）
- **注意：`data.storeInfo.price` 与 `data.productValue[*].price` 已不再返回**（2026-11 起，海螺转纯代售，售价字段整个消失，连热销在售商品也没有）。detail 现在只提供 `out_diff` / `is_recycle` / 规格信息。
- 回收价 = 售价 - `storeInfo.out_diff`，售价从 `home/products` 取。
- `status=400533`（商品不存在）视为 unavailable，不重试、不报错

### 示例 curl

```bash
curl -s 'https://hailuo.dwzjd.com/api/product/detail/2060' \
  -H 'cb-lang: zh-CN' \
  -H 'appid: wx7f7b845076caaf81' \
  -H 'xweb_xhr: 1' \
  -H 'form-type: routine' \
  -H 'content-type: application/json' \
  -H 'accept: */*'
```

## 2. 卡带列表（game id 全量）

- URL: `https://hailuo.dwzjd.com/api/products`
- 方法: GET，每页最多 50 条
- 查询参数: `cid=0&sid=0&keyword=&priceOrder=&salesOrder=&news=0&best=0&store_label_id=&page=1&limit=50&coupon_category_id=&productId=`
- 关键响应字段: 每条记录的 `id`（game id）、`store_name`（卡带名称）、`cate_id`（平台分类）
- 该接口也不返回售价，别用它定价。

## 3. 全量商品 + 售价（定价用）

- URL: `https://hailuo.dwzjd.com/api/home/products`
- 方法: GET，**不带参数时一次返回全部商品**（约 2200 条、2MB）；带 `page` / `limit` 时每页最多 100 条。
- 关键响应字段: `data.list[*].id`、`data.list[*].price`（商品售价 = 最低规格价）、`data.list[*].max_price`（最高规格价）、`data.list[*].is_recycle`、`data.list[*].out_recycle`
- `attrs` 里只有 `stock`，**没有规格价**；`out_diff` 也不在这个接口，要回 detail 取。
- `price` 是最低规格价，`max_price` 是最高规格价。配了 `sku_id` 的商品只有在 `max_price - price <= 20` 时才用 `price` 定价，否则说明最低价是配件或别的版本（Switch Sports 的 9 元绑腿、紫+DLC 的本体 184 vs 同捆 500），记为 `error`。
- 该接口一次拉全量并在单次运行内缓存，30 款卡带只多 1 个请求。

### 示例 curl

```bash
curl -s 'https://hailuo.dwzjd.com/api/home/products' \
  -H 'cb-lang: zh-CN' \
  -H 'appid: wx7f7b845076caaf81' \
  -H 'xweb_xhr: 1' \
  -H 'form-type: routine' \
  -H 'accept-encoding: gzip, deflate, br'
```

## 4. 已废弃 / 需登录，别用

- `https://hailuo.dwzjd.com/api/recycle/list`、`/api/recycle/detail/{id}`：返回 `{"status":110002,"msg":"请登录"}`，需要小程序登录态（`authori-zation: Bearer <token>` + `referer: https://servicewechat.com/wx7f7b845076caaf81/76/page-frame.html`），匿名不可用。
- `https://hailuo.dwzjd.com/api/product/recycle`：公开但只有 `in_diff` / `out_diff` / `tejia`，没有任何绝对售价。
- `https://hailuo.dwzjd.com/api/product/hot`：仍带 `price` 和 `attrs[].price`，但只覆盖 9 个热销商品，不能用于全量定价。

## 5. 登录 token（可选，未验证是否解锁售价）

设置环境变量 `HAILUO_AUTHORIZATION` 后，CLI 会给所有海螺请求带上 `authori-zation: Bearer <token>` 和上面的 referer；没设置时行为完全不变。

- token 从小程序真机抓包或开发者工具里取，形如 `Bearer eyJ...`，不写 `Bearer` 前缀也可以。
- **目前没有验证过它能否让 `product/detail` 恢复 `data.storeInfo.price` / `data.productValue[*].price`**：无效 token 与不带 token 的响应完全一致（200 success、无 price），所以无法用假 token 判断。
- 如果真 token 能恢复规格价，代码会自动走「规格价 - out_diff」，`sku_id` 商品（Switch Sports、紫/朱 DLC）就会得到精确值，无需再改代码。
- 参考项目 `IncrFunc/Nintendo-Card-Price` 里没有可用的明文 token：初版就是 `${HAILUO_AUTHORIZATION}` 占位，`.env.example` 是空值，全历史无 JWT，且 2026-10 的提交已把 `authori-zation` 头整段删掉。
