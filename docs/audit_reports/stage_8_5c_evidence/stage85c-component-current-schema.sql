--
-- PostgreSQL database dump
--

-- Dumped from database version 15.13 (Debian 15.13-1.pgdg110+1)
-- Dumped by pg_dump version 15.13 (Debian 15.13-1.pgdg110+1)

SET statement_timeout = 0;
SET lock_timeout = 0;
SET idle_in_transaction_session_timeout = 0;
SET client_encoding = 'UTF8';
SET standard_conforming_strings = on;
SELECT pg_catalog.set_config('search_path', '', false);
SET check_function_bodies = false;
SET xmloption = content;
SET client_min_messages = warning;
SET row_security = off;

--
-- Name: tiger; Type: SCHEMA; Schema: -; Owner: -
--

CREATE SCHEMA tiger;


--
-- Name: tiger_data; Type: SCHEMA; Schema: -; Owner: -
--

CREATE SCHEMA tiger_data;


--
-- Name: topology; Type: SCHEMA; Schema: -; Owner: -
--

CREATE SCHEMA topology;


--
-- Name: SCHEMA topology; Type: COMMENT; Schema: -; Owner: -
--

COMMENT ON SCHEMA topology IS 'PostGIS Topology schema';


--
-- Name: btree_gist; Type: EXTENSION; Schema: -; Owner: -
--

CREATE EXTENSION IF NOT EXISTS btree_gist WITH SCHEMA public;


--
-- Name: EXTENSION btree_gist; Type: COMMENT; Schema: -; Owner: -
--

COMMENT ON EXTENSION btree_gist IS 'support for indexing common datatypes in GiST';


--
-- Name: fuzzystrmatch; Type: EXTENSION; Schema: -; Owner: -
--

CREATE EXTENSION IF NOT EXISTS fuzzystrmatch WITH SCHEMA public;


--
-- Name: EXTENSION fuzzystrmatch; Type: COMMENT; Schema: -; Owner: -
--

COMMENT ON EXTENSION fuzzystrmatch IS 'determine similarities and distance between strings';


--
-- Name: postgis; Type: EXTENSION; Schema: -; Owner: -
--

CREATE EXTENSION IF NOT EXISTS postgis WITH SCHEMA public;


--
-- Name: EXTENSION postgis; Type: COMMENT; Schema: -; Owner: -
--

COMMENT ON EXTENSION postgis IS 'PostGIS geometry and geography spatial types and functions';


--
-- Name: postgis_tiger_geocoder; Type: EXTENSION; Schema: -; Owner: -
--

CREATE EXTENSION IF NOT EXISTS postgis_tiger_geocoder WITH SCHEMA tiger;


--
-- Name: EXTENSION postgis_tiger_geocoder; Type: COMMENT; Schema: -; Owner: -
--

COMMENT ON EXTENSION postgis_tiger_geocoder IS 'PostGIS tiger geocoder and reverse geocoder';


--
-- Name: postgis_topology; Type: EXTENSION; Schema: -; Owner: -
--

CREATE EXTENSION IF NOT EXISTS postgis_topology WITH SCHEMA topology;


--
-- Name: EXTENSION postgis_topology; Type: COMMENT; Schema: -; Owner: -
--

COMMENT ON EXTENSION postgis_topology IS 'PostGIS topology spatial types and functions';


SET default_tablespace = '';

SET default_table_access_method = heap;

--
-- Name: administrative_regions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.administrative_regions (
    id uuid NOT NULL,
    country_id uuid NOT NULL,
    code text NOT NULL,
    name text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    boundary public.geometry(MultiPolygon,4326),
    CONSTRAINT administrative_regions_boundary_valid CHECK (((boundary IS NULL) OR (public.st_isvalid(boundary) AND (NOT public.st_isempty(boundary)))))
);


--
-- Name: countries; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.countries (
    id uuid NOT NULL,
    code text NOT NULL,
    name text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: driver_metric_events; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.driver_metric_events (
    event_id uuid NOT NULL,
    driver_id uuid NOT NULL,
    event_type character varying(100) NOT NULL,
    processed_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: driver_metrics; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.driver_metrics (
    driver_id uuid NOT NULL,
    offered_count bigint DEFAULT 0 NOT NULL,
    acked_count bigint DEFAULT 0 NOT NULL,
    accepted_count bigint DEFAULT 0 NOT NULL,
    rejected_count bigint DEFAULT 0 NOT NULL,
    timeout_count bigint DEFAULT 0 NOT NULL,
    completed_rides bigint DEFAULT 0 NOT NULL,
    cancelled_count bigint DEFAULT 0 NOT NULL,
    acceptance_rate double precision DEFAULT 1.0 NOT NULL,
    rejection_rate double precision DEFAULT 0.0 NOT NULL,
    timeout_rate double precision DEFAULT 0.0 NOT NULL,
    cancellation_rate double precision DEFAULT 0.0 NOT NULL,
    last_offered_at timestamp without time zone,
    last_accepted_at timestamp without time zone,
    last_completed_at timestamp without time zone,
    updated_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: driver_push_tokens; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.driver_push_tokens (
    driver_id uuid NOT NULL,
    device_id character varying(150) NOT NULL,
    platform character varying(20) NOT NULL,
    token text NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: driver_region_authorizations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.driver_region_authorizations (
    driver_id uuid NOT NULL,
    administrative_region_id uuid NOT NULL,
    active boolean DEFAULT false NOT NULL
);


--
-- Name: drivers; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.drivers (
    id uuid NOT NULL,
    reserved_for_ride uuid,
    reserved_at timestamp without time zone,
    status character varying(20) NOT NULL,
    rating double precision DEFAULT 5.0,
    acceptance_rate double precision DEFAULT 1.0,
    cancellation_rate double precision DEFAULT 0.0,
    timeout_rate double precision DEFAULT 0.0,
    completed_rides integer DEFAULT 0,
    last_assigned_at timestamp without time zone,
    lat double precision DEFAULT 0,
    lng double precision DEFAULT 0,
    status_revision bigint DEFAULT 0 NOT NULL
);


--
-- Name: localities; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.localities (
    id uuid NOT NULL,
    administrative_region_id uuid NOT NULL,
    name text NOT NULL,
    slug text NOT NULL,
    boundary public.geometry(MultiPolygon,4326) NOT NULL,
    status text DEFAULT 'DRAFT'::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT localities_boundary_check CHECK (public.st_isvalid(boundary)),
    CONSTRAINT localities_boundary_check1 CHECK ((NOT public.st_isempty(boundary))),
    CONSTRAINT localities_status_check CHECK ((status = ANY (ARRAY['DRAFT'::text, 'ACTIVE'::text, 'INACTIVE'::text])))
);


--
-- Name: locality_h3_cells; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.locality_h3_cells (
    locality_id uuid NOT NULL,
    h3_cell text NOT NULL,
    h3_resolution smallint NOT NULL,
    derived_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT locality_h3_cells_h3_resolution_check CHECK (((h3_resolution >= 0) AND (h3_resolution <= 15)))
);


--
-- Name: outbox_events; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.outbox_events (
    id uuid NOT NULL,
    aggregate_id uuid NOT NULL,
    event_type character varying(100) NOT NULL,
    payload jsonb NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    published boolean DEFAULT false NOT NULL,
    processed_at timestamp without time zone,
    publication_order bigint NOT NULL,
    claim_token uuid,
    claimed_until timestamp with time zone,
    attempt_count integer DEFAULT 0 NOT NULL,
    next_attempt_at timestamp with time zone DEFAULT '-infinity'::timestamp with time zone NOT NULL,
    CONSTRAINT chk_outbox_claim_pair CHECK (((claim_token IS NULL) = (claimed_until IS NULL)))
);


--
-- Name: outbox_events_publication_order_seq; Type: SEQUENCE; Schema: public; Owner: -
--

ALTER TABLE public.outbox_events ALTER COLUMN publication_order ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.outbox_events_publication_order_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: processed_events; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.processed_events (
    event_id uuid NOT NULL,
    consumer_name character varying(100) NOT NULL,
    processed_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: ride_driver_offers; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ride_driver_offers (
    ride_id uuid NOT NULL,
    driver_id uuid NOT NULL,
    status character varying(20) NOT NULL,
    attempt integer NOT NULL,
    created_at timestamp without time zone DEFAULT now(),
    expires_at timestamp with time zone NOT NULL,
    reservation_owner uuid
);


--
-- Name: rides; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.rides (
    id uuid NOT NULL,
    rider_id uuid NOT NULL,
    driver_id uuid,
    status character varying(20) NOT NULL,
    version integer DEFAULT 0 NOT NULL,
    created_at timestamp without time zone NOT NULL,
    updated_at timestamp without time zone NOT NULL,
    pickup_latitude double precision NOT NULL,
    pickup_longitude double precision NOT NULL,
    dispatch_attempt integer DEFAULT 0 NOT NULL,
    destination_latitude double precision,
    destination_longitude double precision,
    pickup_administrative_region_id uuid,
    destination_administrative_region_id uuid,
    pickup_service_area_id uuid,
    destination_service_area_id uuid,
    matching_max_attempts integer DEFAULT 5 NOT NULL,
    matching_retry_interval_ms bigint DEFAULT 10000 NOT NULL,
    matching_deadline_at timestamp with time zone DEFAULT (clock_timestamp() + '00:02:00'::interval) NOT NULL,
    CONSTRAINT rides_destination_coordinates_valid CHECK (((destination_latitude IS NULL) OR ((destination_latitude >= ('-90'::integer)::double precision) AND (destination_latitude <= (90)::double precision)))),
    CONSTRAINT rides_destination_longitude_valid CHECK (((destination_longitude IS NULL) OR ((destination_longitude >= ('-180'::integer)::double precision) AND (destination_longitude <= (180)::double precision)))),
    CONSTRAINT rides_matching_max_attempts_check CHECK (((matching_max_attempts >= 1) AND (matching_max_attempts <= 5))),
    CONSTRAINT rides_matching_retry_interval_ms_check CHECK (((matching_retry_interval_ms >= 1) AND (matching_retry_interval_ms <= 60000)))
);


--
-- Name: schema_migrations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.schema_migrations (
    version bigint NOT NULL,
    dirty boolean NOT NULL
);


--
-- Name: service_area_routes; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.service_area_routes (
    id uuid NOT NULL,
    origin_area_id uuid NOT NULL,
    destination_area_id uuid,
    destination_region_id uuid,
    active boolean DEFAULT false NOT NULL,
    CONSTRAINT service_area_routes_check CHECK ((num_nonnulls(destination_area_id, destination_region_id) = 1))
);


--
-- Name: service_areas; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.service_areas (
    id uuid NOT NULL,
    name text NOT NULL,
    boundary public.geometry(MultiPolygon,4326) NOT NULL,
    status text DEFAULT 'DRAFT'::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT service_areas_boundary_check CHECK ((public.st_isvalid(boundary) AND (NOT public.st_isempty(boundary)))),
    CONSTRAINT service_areas_status_check CHECK ((status = ANY (ARRAY['DRAFT'::text, 'ACTIVE'::text, 'INACTIVE'::text])))
);


--
-- Name: surge_policies; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.surge_policies (
    id uuid NOT NULL,
    locality_id uuid NOT NULL,
    version bigint NOT NULL,
    status text NOT NULL,
    min_multiplier double precision DEFAULT 1.0 NOT NULL,
    max_multiplier double precision DEFAULT 1.5 NOT NULL,
    minimum_demand integer DEFAULT 3 NOT NULL,
    effective_from timestamp with time zone NOT NULL,
    effective_until timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT surge_policies_check CHECK (((max_multiplier >= min_multiplier) AND (max_multiplier <= (1.75)::double precision))),
    CONSTRAINT surge_policies_check1 CHECK (((effective_until IS NULL) OR (effective_until > effective_from))),
    CONSTRAINT surge_policies_min_multiplier_check CHECK ((min_multiplier >= (1.0)::double precision)),
    CONSTRAINT surge_policies_minimum_demand_check CHECK ((minimum_demand >= 0)),
    CONSTRAINT surge_policies_status_check CHECK ((status = ANY (ARRAY['ACTIVE'::text, 'INACTIVE'::text]))),
    CONSTRAINT surge_policies_version_check CHECK ((version > 0))
);


--
-- Name: surge_policy_tiers; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.surge_policy_tiers (
    policy_id uuid NOT NULL,
    min_imbalance_ratio double precision NOT NULL,
    multiplier double precision NOT NULL,
    CONSTRAINT surge_policy_tiers_min_imbalance_ratio_check CHECK ((min_imbalance_ratio > (0)::double precision)),
    CONSTRAINT surge_policy_tiers_multiplier_check CHECK (((multiplier >= (1.0)::double precision) AND (multiplier <= (1.75)::double precision)))
);


--
-- Name: administrative_regions administrative_regions_country_id_code_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.administrative_regions
    ADD CONSTRAINT administrative_regions_country_id_code_key UNIQUE (country_id, code);


--
-- Name: administrative_regions administrative_regions_country_id_name_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.administrative_regions
    ADD CONSTRAINT administrative_regions_country_id_name_key UNIQUE (country_id, name);


--
-- Name: administrative_regions administrative_regions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.administrative_regions
    ADD CONSTRAINT administrative_regions_pkey PRIMARY KEY (id);


--
-- Name: countries countries_code_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.countries
    ADD CONSTRAINT countries_code_key UNIQUE (code);


--
-- Name: countries countries_name_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.countries
    ADD CONSTRAINT countries_name_key UNIQUE (name);


--
-- Name: countries countries_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.countries
    ADD CONSTRAINT countries_pkey PRIMARY KEY (id);


--
-- Name: driver_metric_events driver_metric_events_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.driver_metric_events
    ADD CONSTRAINT driver_metric_events_pkey PRIMARY KEY (event_id);


--
-- Name: driver_metrics driver_metrics_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.driver_metrics
    ADD CONSTRAINT driver_metrics_pkey PRIMARY KEY (driver_id);


--
-- Name: driver_push_tokens driver_push_tokens_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.driver_push_tokens
    ADD CONSTRAINT driver_push_tokens_pkey PRIMARY KEY (driver_id, device_id);


--
-- Name: driver_region_authorizations driver_region_authorizations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.driver_region_authorizations
    ADD CONSTRAINT driver_region_authorizations_pkey PRIMARY KEY (driver_id, administrative_region_id);


--
-- Name: drivers drivers_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.drivers
    ADD CONSTRAINT drivers_pkey PRIMARY KEY (id);


--
-- Name: surge_policies ex_surge_policies_active_effective_period; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.surge_policies
    ADD CONSTRAINT ex_surge_policies_active_effective_period EXCLUDE USING gist (locality_id WITH =, tstzrange(effective_from, effective_until, '[)'::text) WITH &&) WHERE ((status = 'ACTIVE'::text));


--
-- Name: localities localities_administrative_region_id_slug_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.localities
    ADD CONSTRAINT localities_administrative_region_id_slug_key UNIQUE (administrative_region_id, slug);


--
-- Name: localities localities_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.localities
    ADD CONSTRAINT localities_pkey PRIMARY KEY (id);


--
-- Name: locality_h3_cells locality_h3_cells_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.locality_h3_cells
    ADD CONSTRAINT locality_h3_cells_pkey PRIMARY KEY (locality_id, h3_cell);


--
-- Name: outbox_events outbox_events_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.outbox_events
    ADD CONSTRAINT outbox_events_pkey PRIMARY KEY (id);


--
-- Name: processed_events processed_events_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.processed_events
    ADD CONSTRAINT processed_events_pkey PRIMARY KEY (event_id, consumer_name);


--
-- Name: ride_driver_offers ride_driver_offers_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ride_driver_offers
    ADD CONSTRAINT ride_driver_offers_pkey PRIMARY KEY (ride_id, driver_id);


--
-- Name: rides rides_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rides
    ADD CONSTRAINT rides_pkey PRIMARY KEY (id);


--
-- Name: schema_migrations schema_migrations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.schema_migrations
    ADD CONSTRAINT schema_migrations_pkey PRIMARY KEY (version);


--
-- Name: service_area_routes service_area_routes_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.service_area_routes
    ADD CONSTRAINT service_area_routes_pkey PRIMARY KEY (id);


--
-- Name: service_areas service_areas_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.service_areas
    ADD CONSTRAINT service_areas_pkey PRIMARY KEY (id);


--
-- Name: surge_policies surge_policies_locality_id_version_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.surge_policies
    ADD CONSTRAINT surge_policies_locality_id_version_key UNIQUE (locality_id, version);


--
-- Name: surge_policies surge_policies_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.surge_policies
    ADD CONSTRAINT surge_policies_pkey PRIMARY KEY (id);


--
-- Name: surge_policy_tiers surge_policy_tiers_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.surge_policy_tiers
    ADD CONSTRAINT surge_policy_tiers_pkey PRIMARY KEY (policy_id, min_imbalance_ratio);


--
-- Name: locality_h3_cells uq_locality_h3_cell; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.locality_h3_cells
    ADD CONSTRAINT uq_locality_h3_cell UNIQUE (h3_cell);


--
-- Name: outbox_events uq_outbox_publication_order; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.outbox_events
    ADD CONSTRAINT uq_outbox_publication_order UNIQUE (publication_order);


--
-- Name: idx_administrative_regions_boundary; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_administrative_regions_boundary ON public.administrative_regions USING gist (boundary);


--
-- Name: idx_driver_push_tokens_driver; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_driver_push_tokens_driver ON public.driver_push_tokens USING btree (driver_id);


--
-- Name: idx_driver_push_tokens_enabled; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_driver_push_tokens_enabled ON public.driver_push_tokens USING btree (driver_id, enabled);


--
-- Name: idx_drivers_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_drivers_status ON public.drivers USING btree (status);


--
-- Name: idx_localities_boundary; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_localities_boundary ON public.localities USING gist (boundary);


--
-- Name: idx_localities_region_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_localities_region_status ON public.localities USING btree (administrative_region_id, status);


--
-- Name: idx_outbox_pending_aggregate_order; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_outbox_pending_aggregate_order ON public.outbox_events USING btree (aggregate_id, publication_order) WHERE (published = false);


--
-- Name: idx_outbox_pending_order; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_outbox_pending_order ON public.outbox_events USING btree (publication_order) WHERE (published = false);


--
-- Name: idx_ride_offers_driver_pending; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ride_offers_driver_pending ON public.ride_driver_offers USING btree (driver_id, expires_at, ride_id) WHERE ((status)::text = 'OFFERED'::text);


--
-- Name: idx_ride_offers_due; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ride_offers_due ON public.ride_driver_offers USING btree (expires_at, ride_id, driver_id) WHERE ((status)::text = 'OFFERED'::text);


--
-- Name: idx_ride_offers_ride; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ride_offers_ride ON public.ride_driver_offers USING btree (ride_id);


--
-- Name: idx_rides_id_version; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_rides_id_version ON public.rides USING btree (id, version);


--
-- Name: idx_rides_matching_deadline; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_rides_matching_deadline ON public.rides USING btree (matching_deadline_at, id) WHERE ((status)::text = ANY ((ARRAY['REQUESTED'::character varying, 'MATCHING'::character varying])::text[]));


--
-- Name: idx_rides_one_active_assignment_per_driver; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX idx_rides_one_active_assignment_per_driver ON public.rides USING btree (driver_id) WHERE ((driver_id IS NOT NULL) AND ((status)::text = ANY ((ARRAY['ACCEPTED'::character varying, 'ARRIVED'::character varying, 'STARTED'::character varying])::text[])));


--
-- Name: idx_rides_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_rides_status ON public.rides USING btree (status);


--
-- Name: idx_service_area_routes_area; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX idx_service_area_routes_area ON public.service_area_routes USING btree (origin_area_id, destination_area_id) WHERE (destination_area_id IS NOT NULL);


--
-- Name: idx_service_area_routes_region; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX idx_service_area_routes_region ON public.service_area_routes USING btree (origin_area_id, destination_region_id) WHERE (destination_region_id IS NOT NULL);


--
-- Name: idx_service_areas_boundary; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_service_areas_boundary ON public.service_areas USING gist (boundary);


--
-- Name: idx_surge_policies_runtime; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_surge_policies_runtime ON public.surge_policies USING btree (locality_id, status, effective_from, effective_until);


--
-- Name: administrative_regions administrative_regions_country_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.administrative_regions
    ADD CONSTRAINT administrative_regions_country_id_fkey FOREIGN KEY (country_id) REFERENCES public.countries(id);


--
-- Name: driver_region_authorizations driver_region_authorizations_administrative_region_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.driver_region_authorizations
    ADD CONSTRAINT driver_region_authorizations_administrative_region_id_fkey FOREIGN KEY (administrative_region_id) REFERENCES public.administrative_regions(id);


--
-- Name: driver_region_authorizations driver_region_authorizations_driver_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.driver_region_authorizations
    ADD CONSTRAINT driver_region_authorizations_driver_id_fkey FOREIGN KEY (driver_id) REFERENCES public.drivers(id);


--
-- Name: localities localities_administrative_region_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.localities
    ADD CONSTRAINT localities_administrative_region_id_fkey FOREIGN KEY (administrative_region_id) REFERENCES public.administrative_regions(id);


--
-- Name: locality_h3_cells locality_h3_cells_locality_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.locality_h3_cells
    ADD CONSTRAINT locality_h3_cells_locality_id_fkey FOREIGN KEY (locality_id) REFERENCES public.localities(id);


--
-- Name: rides rides_destination_administrative_region_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rides
    ADD CONSTRAINT rides_destination_administrative_region_id_fkey FOREIGN KEY (destination_administrative_region_id) REFERENCES public.administrative_regions(id);


--
-- Name: rides rides_destination_service_area_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rides
    ADD CONSTRAINT rides_destination_service_area_id_fkey FOREIGN KEY (destination_service_area_id) REFERENCES public.service_areas(id);


--
-- Name: rides rides_pickup_administrative_region_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rides
    ADD CONSTRAINT rides_pickup_administrative_region_id_fkey FOREIGN KEY (pickup_administrative_region_id) REFERENCES public.administrative_regions(id);


--
-- Name: rides rides_pickup_service_area_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rides
    ADD CONSTRAINT rides_pickup_service_area_id_fkey FOREIGN KEY (pickup_service_area_id) REFERENCES public.service_areas(id);


--
-- Name: service_area_routes service_area_routes_destination_area_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.service_area_routes
    ADD CONSTRAINT service_area_routes_destination_area_id_fkey FOREIGN KEY (destination_area_id) REFERENCES public.service_areas(id);


--
-- Name: service_area_routes service_area_routes_destination_region_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.service_area_routes
    ADD CONSTRAINT service_area_routes_destination_region_id_fkey FOREIGN KEY (destination_region_id) REFERENCES public.administrative_regions(id);


--
-- Name: service_area_routes service_area_routes_origin_area_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.service_area_routes
    ADD CONSTRAINT service_area_routes_origin_area_id_fkey FOREIGN KEY (origin_area_id) REFERENCES public.service_areas(id);


--
-- Name: surge_policies surge_policies_locality_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.surge_policies
    ADD CONSTRAINT surge_policies_locality_id_fkey FOREIGN KEY (locality_id) REFERENCES public.localities(id);


--
-- Name: surge_policy_tiers surge_policy_tiers_policy_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.surge_policy_tiers
    ADD CONSTRAINT surge_policy_tiers_policy_id_fkey FOREIGN KEY (policy_id) REFERENCES public.surge_policies(id) ON DELETE CASCADE;


--
-- PostgreSQL database dump complete
--

