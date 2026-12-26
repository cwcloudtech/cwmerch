import { Link } from "react-router-dom";
import { usePermalinks } from "../lib/permalinks";
import { notifyAdded } from "./CartAddedToast";
import { FiExternalLink, FiShoppingBag, FiSliders } from "react-icons/fi";
import Price from "./Price";
import { Stars, TagBadges } from "./ui";
import { trackAddToCart } from "../lib/analytics";
import { useShop } from "../context/ShopContext";
import { useCart } from "../context/CartContext";
import Img from "./Img";
import { useI18n } from "../i18n/I18nContext";
import type { Product } from "../api/types";

const ProductCard = ({ product }: { product: Product }) => {
  const links = usePermalinks();
  const { addItem } = useCart();
  const { settings } = useShop();
  const { t } = useI18n();
  const image = product.images?.[0];
  const simple = product.type === "simple" && product.stockStatus !== "outofstock";

  const quickAdd = () => {
    addItem(product.id, 0, 1, product.soldIndividually);
    trackAddToCart(product, null, 1, settings.currency);
    notifyAdded(t("cart.added", { name: product.name }));
  };

  return (
    <article className="product-card">
      <Link to={links.product(product)} className="product-card-media">
        <Img src={image?.src} alt={image?.alt || product.name} loading="lazy" />
        {product.onSale && <span className="sale-flash">{t("product.sale")}</span>}
        {product.stockStatus === "outofstock" && <span className="oos-flash">{t("product.outOfStock")}</span>}
      </Link>
      <div className="product-card-body">
        {/* the product's tags, under its photo: each badge opens the tag's page */}
        <TagBadges tags={product.tags} linkOf={links.tag} className="product-card-tags" />
        <h3 className="product-card-title">
          <Link to={links.product(product)}>{product.name}</Link>
        </h3>
        {Number(product.ratingCount) > 0 && <Stars rating={product.averageRating} count={product.ratingCount} />}
        <Price item={product} />
      </div>
      <div className="product-card-actions">
        {simple ? (
          <button type="button" className="btn btn-primary btn-sm btn-block" onClick={quickAdd}>
            <FiShoppingBag aria-hidden="true" /> {t("product.addToCart")}
          </button>
        ) : product.type === "external" && product.externalUrl ? (
          <a className="btn btn-secondary btn-sm btn-block" href={product.externalUrl} target="_blank" rel="noopener noreferrer">
            <FiExternalLink aria-hidden="true" /> {product.buttonText || t("product.buy")}
          </a>
        ) : (
          <Link className="btn btn-secondary btn-sm btn-block" to={links.product(product)}>
            <FiSliders aria-hidden="true" /> {product.type === "variable" ? t("product.selectOptions") : t("product.viewProduct")}
          </Link>
        )}
      </div>
    </article>
  );
};

// ProductGrid: the products, 2 to 6 per row on a computer when `columns` says so.
export const ProductGrid = ({ products, columns }: { products: Product[]; columns?: number | string }) => {
  const n = Number(columns) >= 2 && Number(columns) <= 6 ? Number(columns) : 0;
  return (
  <div className={n ? "product-grid has-cols" : "product-grid"} style={n ? { "--product-cols": n } : undefined}>
    {products.map((p) => (
      <ProductCard key={p.id} product={p} />
    ))}
  </div>
  );
};

export default ProductCard;
